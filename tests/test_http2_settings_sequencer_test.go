package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-safety-net-01"
)

func newSettingsSequencer(max int) *impl.Http2SettingsSequencer {
	return impl.NewHttp2SettingsSequencer(impl.Http2SettingsConfig{MaxPending: max})
}

func setting(id uint16, value uint32) impl.Http2Setting {
	return impl.Http2Setting{ID: id, Value: value}
}

func mustSendSettings(t *testing.T, s *impl.Http2SettingsSequencer, settings ...impl.Http2Setting) uint64 {
	t.Helper()
	sequence, err := s.Send(settings)
	if err != nil {
		t.Fatalf("Send(%v) failed: %v", settings, err)
	}
	return sequence
}

func TestSendValidatesSettings(t *testing.T) {
	s := newSettingsSequencer(4)
	if _, err := s.Send(nil); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("nil settings error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("empty settings error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(1, 100), setting(1, 200)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("duplicate identifier error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(0, 100)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("zero identifier error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(7, 100)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("unknown identifier error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(2, 2)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("bad enable-push error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(5, 16383)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("small max-frame error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(5, 16777216)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("large max-frame error = %v, want ErrInvalidSetting", err)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(4, 2147483648)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("large window error = %v, want ErrInvalidSetting", err)
	}
	if stats := s.Stats(); stats.Sent != 0 || stats.Pending != 0 || s.Watermark() != 0 {
		t.Fatalf("state after rejected sends = %+v watermark %d, want empty", stats, s.Watermark())
	}
}

func TestSendAssignsIncreasingSequences(t *testing.T) {
	s := newSettingsSequencer(4)
	first := mustSendSettings(t, s, setting(1, 4096), setting(3, 100))
	second := mustSendSettings(t, s, setting(4, 65535))
	if first != 1 || second != 2 {
		t.Fatalf("sequences = %d/%d, want 1/2", first, second)
	}
	frame, ok := s.Frame(first)
	if !ok || frame.Sequence != first || frame.State != impl.SettingsPending {
		t.Fatalf("Frame(%d) = %+v/%v, want a pending first frame", first, frame, ok)
	}
	if len(frame.Settings) != 2 || frame.Settings[0] != setting(1, 4096) || frame.Settings[1] != setting(3, 100) {
		t.Fatalf("frame settings = %v, want the two sent settings", frame.Settings)
	}
	if s.Pending() != 2 || s.Watermark() != 0 {
		t.Fatalf("pending/watermark = %d/%d, want 2/0", s.Pending(), s.Watermark())
	}
	if stats := s.Stats(); stats.Sent != 2 || stats.Pending != 2 || stats.Applied != 0 {
		t.Fatalf("stats = %+v, want two pending sends", stats)
	}
}

func TestAcknowledgeInOrderApplies(t *testing.T) {
	s := newSettingsSequencer(4)
	first := mustSendSettings(t, s, setting(1, 4096))
	if err := s.Acknowledge(first); err != nil {
		t.Fatalf("Acknowledge(%d) failed: %v", first, err)
	}
	if s.Watermark() != 1 {
		t.Fatalf("watermark = %d, want 1", s.Watermark())
	}
	frame, ok := s.Frame(first)
	if !ok || frame.State != impl.SettingsApplied {
		t.Fatalf("frame after acknowledgement = %+v/%v, want applied", frame, ok)
	}
	if s.Pending() != 0 {
		t.Fatalf("pending = %d, want 0", s.Pending())
	}
	second := mustSendSettings(t, s, setting(3, 25))
	if err := s.Acknowledge(second); err != nil {
		t.Fatalf("Acknowledge(%d) failed: %v", second, err)
	}
	if s.Watermark() != 2 || s.Pending() != 0 {
		t.Fatalf("watermark/pending = %d/%d, want 2/0", s.Watermark(), s.Pending())
	}
}

func TestEffectiveMergesAppliedSettings(t *testing.T) {
	s := newSettingsSequencer(4)
	first := mustSendSettings(t, s, setting(1, 4096), setting(3, 100))
	if err := s.Acknowledge(first); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	effective := s.Effective()
	if len(effective) != 2 || effective[0] != setting(1, 4096) || effective[1] != setting(3, 100) {
		t.Fatalf("effective = %v, want [1:4096 3:100]", effective)
	}
	second := mustSendSettings(t, s, setting(3, 200), setting(4, 65535))
	if err := s.Acknowledge(second); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	effective = s.Effective()
	if len(effective) != 3 || effective[0] != setting(1, 4096) || effective[1] != setting(3, 200) || effective[2] != setting(4, 65535) {
		t.Fatalf("merged effective = %v, want [1:4096 3:200 4:65535]", effective)
	}
}

func TestAcknowledgeRejectsUnknownSequence(t *testing.T) {
	s := newSettingsSequencer(4)
	if err := s.Acknowledge(0); !errors.Is(err, impl.ErrUnknownSequence) {
		t.Fatalf("zero sequence error = %v, want ErrUnknownSequence", err)
	}
	if err := s.Acknowledge(99); !errors.Is(err, impl.ErrUnknownSequence) {
		t.Fatalf("unsent sequence error = %v, want ErrUnknownSequence", err)
	}
	first := mustSendSettings(t, s, setting(1, 100))
	if err := s.Acknowledge(first + 1); !errors.Is(err, impl.ErrUnknownSequence) {
		t.Fatalf("future sequence error = %v, want ErrUnknownSequence", err)
	}
	if s.Watermark() != 0 {
		t.Fatalf("watermark = %d, want 0", s.Watermark())
	}
	frame, _ := s.Frame(first)
	if frame.State != impl.SettingsPending {
		t.Fatalf("frame state = %q, want pending", frame.State)
	}
}

func TestFrameReturnsIsolatedCopy(t *testing.T) {
	s := newSettingsSequencer(4)
	if _, ok := s.Frame(1); ok {
		t.Fatal("Frame(1) reported a frame before any send")
	}
	first := mustSendSettings(t, s, setting(1, 100))
	frame, ok := s.Frame(first)
	if !ok || len(frame.Settings) != 1 {
		t.Fatalf("Frame(%d) = %+v/%v, want one setting", first, frame, ok)
	}
	frame.Settings[0].Value = 999
	again, _ := s.Frame(first)
	if again.Settings[0].Value != 100 {
		t.Fatalf("stored setting changed to %d after mutating the returned frame", again.Settings[0].Value)
	}
	if err := s.Acknowledge(first); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	effective := s.Effective()
	effective[0].Value = 777
	if got := s.Effective(); got[0].Value != 100 {
		t.Fatalf("effective setting changed to %d after mutating the returned slice", got[0].Value)
	}
}

func TestPendingBudgetCapsSentFrames(t *testing.T) {
	s := newSettingsSequencer(2)
	mustSendSettings(t, s, setting(1, 1))
	mustSendSettings(t, s, setting(2, 1))
	if _, err := s.Send([]impl.Http2Setting{setting(3, 10)}); !errors.Is(err, impl.ErrSettingsBudget) {
		t.Fatalf("over-budget send error = %v, want ErrSettingsBudget", err)
	}
	if stats := s.Stats(); stats.Sent != 2 || stats.Pending != 2 {
		t.Fatalf("stats at budget = %+v, want two pending frames", stats)
	}
	if err := s.Acknowledge(1); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	third := mustSendSettings(t, s, setting(3, 10))
	if third != 3 {
		t.Fatalf("sequence after budget release = %d, want 3", third)
	}
	if s.Pending() != 2 || s.Watermark() != 1 {
		t.Fatalf("pending/watermark = %d/%d, want 2/1", s.Pending(), s.Watermark())
	}
}

func TestStatsCounts(t *testing.T) {
	s := newSettingsSequencer(4)
	mustSendSettings(t, s, setting(1, 100))
	mustSendSettings(t, s, setting(3, 200))
	mustSendSettings(t, s, setting(4, 300))
	if err := s.Acknowledge(1); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	stats := s.Stats()
	if stats.Sent != 3 || stats.Pending != 2 || stats.Applied != 1 || stats.EffectiveSettings != 1 {
		t.Fatalf("stats after first acknowledgement = %+v, want sent 3, pending 2, applied 1, effective 1", stats)
	}
	if err := s.Acknowledge(2); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	stats = s.Stats()
	if stats.Pending != 1 || stats.Applied != 2 || stats.EffectiveSettings != 2 {
		t.Fatalf("stats after second acknowledgement = %+v, want pending 1, applied 2, effective 2", stats)
	}
}

func TestSnapshotRestorePreservesWatermark(t *testing.T) {
	s := newSettingsSequencer(4)
	first := mustSendSettings(t, s, setting(1, 4096))
	second := mustSendSettings(t, s, setting(3, 100))
	if err := s.Acknowledge(first); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	if err := s.Acknowledge(second); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	third := mustSendSettings(t, s, setting(4, 65535))
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewHttp2SettingsSequencer(impl.Http2SettingsConfig{MaxPending: 99})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxPending != 4 {
		t.Fatalf("restored bound = %d, want 4", restored.Config().MaxPending)
	}
	if restored.Watermark() != 2 || restored.Pending() != 1 {
		t.Fatalf("restored watermark/pending = %d/%d, want 2/1", restored.Watermark(), restored.Pending())
	}
	if effective := restored.Effective(); len(effective) != 2 || effective[0] != setting(1, 4096) || effective[1] != setting(3, 100) {
		t.Fatalf("restored effective = %v, want [1:4096 3:100]", effective)
	}
	frame, ok := restored.Frame(third)
	if !ok || frame.State != impl.SettingsPending {
		t.Fatalf("restored third frame = %+v/%v, want pending", frame, ok)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if err := restored.Acknowledge(third); err != nil {
		t.Fatalf("Acknowledge after restore failed: %v", err)
	}
	if restored.Watermark() != 3 {
		t.Fatalf("watermark after restored acknowledgement = %d, want 3", restored.Watermark())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newSettingsSequencer(4)
	first := mustSendSettings(t, s, setting(1, 100))
	if err := s.Acknowledge(first); err != nil {
		t.Fatalf("Acknowledge failed: %v", err)
	}
	second := mustSendSettings(t, s, setting(3, 200))
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore([]byte(`{"version":2,"config":{},"nextSequence":0,"watermark":0,"frames":[]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("version restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Watermark() != 1 || s.Pending() != 1 {
		t.Fatalf("watermark/pending after malformed restore = %d/%d, want 1/1", s.Watermark(), s.Pending())
	}
	frame, ok := s.Frame(second)
	if !ok || frame.State != impl.SettingsPending {
		t.Fatalf("second frame after malformed restore = %+v/%v, want pending", frame, ok)
	}
}

func TestConfigMaxPending(t *testing.T) {
	s := newSettingsSequencer(3)
	if s.Config().MaxPending != 3 {
		t.Fatalf("Config = %+v, want bound 3", s.Config())
	}
	for i := 1; i <= 3; i++ {
		mustSendSettings(t, s, setting(1, uint32(i)))
	}
	if _, err := s.Send([]impl.Http2Setting{setting(1, 4)}); !errors.Is(err, impl.ErrSettingsBudget) {
		t.Fatalf("over-budget send error = %v, want ErrSettingsBudget", err)
	}
	unlimited := newSettingsSequencer(0)
	for i := 1; i <= 10; i++ {
		mustSendSettings(t, unlimited, setting(1, uint32(i)))
	}
	if unlimited.Pending() != 10 {
		t.Fatalf("unlimited pending = %d, want 10", unlimited.Pending())
	}
}

func TestSettingBoundariesAccepted(t *testing.T) {
	s := newSettingsSequencer(0)
	cases := [][]impl.Http2Setting{
		{setting(1, 0)},
		{setting(2, 0)},
		{setting(2, 1)},
		{setting(3, 0)},
		{setting(4, 2147483647)},
		{setting(5, 16384)},
		{setting(5, 16777215)},
		{setting(6, 0)},
	}
	for index, settings := range cases {
		sequence := mustSendSettings(t, s, settings...)
		if sequence != uint64(index+1) {
			t.Fatalf("sequence for case %d = %d, want %d", index, sequence, index+1)
		}
	}
	if stats := s.Stats(); stats.Sent != len(cases) || stats.Pending != len(cases) {
		t.Fatalf("stats = %+v, want %d pending frames", stats, len(cases))
	}
}

func TestInvalidSendDoesNotConsumeSequence(t *testing.T) {
	s := newSettingsSequencer(4)
	if _, err := s.Send([]impl.Http2Setting{setting(0, 1)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("invalid send error = %v, want ErrInvalidSetting", err)
	}
	first := mustSendSettings(t, s, setting(1, 100))
	if first != 1 {
		t.Fatalf("first valid sequence = %d, want 1", first)
	}
	if _, err := s.Send([]impl.Http2Setting{setting(4, 2147483648)}); !errors.Is(err, impl.ErrInvalidSetting) {
		t.Fatalf("second invalid send error = %v, want ErrInvalidSetting", err)
	}
	second := mustSendSettings(t, s, setting(3, 200))
	if second != 2 {
		t.Fatalf("second valid sequence = %d, want 2", second)
	}
	if s.Watermark() != 0 || s.Pending() != 2 {
		t.Fatalf("watermark/pending = %d/%d, want 0/2", s.Watermark(), s.Pending())
	}
}

func TestEmptySnapshotRoundTrip(t *testing.T) {
	s := newSettingsSequencer(2)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot of empty sequencer failed: %v", err)
	}
	restored := impl.NewHttp2SettingsSequencer(impl.Http2SettingsConfig{MaxPending: 5})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore of empty snapshot failed: %v", err)
	}
	if restored.Watermark() != 0 || restored.Pending() != 0 || len(restored.Effective()) != 0 {
		t.Fatalf("restored empty state = watermark %d pending %d effective %v", restored.Watermark(), restored.Pending(), restored.Effective())
	}
	if restored.Config().MaxPending != 2 {
		t.Fatalf("restored bound = %d, want 2", restored.Config().MaxPending)
	}
	first := mustSendSettings(t, restored, setting(1, 100))
	if err := restored.Acknowledge(first); err != nil {
		t.Fatalf("Acknowledge after empty restore failed: %v", err)
	}
	if restored.Watermark() != 1 {
		t.Fatalf("watermark after empty restore = %d, want 1", restored.Watermark())
	}
}

func TestRestoreRejectsInconsistentSnapshot(t *testing.T) {
	s := newSettingsSequencer(4)
	inconsistent := []byte(`{"version":1,"config":{"MaxPending":4},"nextSequence":1,"watermark":1,"frames":[{"sequence":1,"settings":[{"id":1,"value":100}],"state":"pending"}]}`)
	if err := s.Restore(inconsistent); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("inconsistent snapshot error = %v, want ErrBadSnapshot", err)
	}
	gap := []byte(`{"version":1,"config":{"MaxPending":4},"nextSequence":2,"watermark":0,"frames":[{"sequence":2,"settings":[{"id":1,"value":100}],"state":"pending"}]}`)
	if err := s.Restore(gap); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("sequence gap restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Watermark() != 0 || s.Pending() != 0 {
		t.Fatalf("state after rejected snapshots = watermark %d pending %d, want empty", s.Watermark(), s.Pending())
	}
}
