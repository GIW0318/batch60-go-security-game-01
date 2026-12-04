package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-net-06"
)

func newArbiter(max int) *impl.IpsecSelectorArbiter {
	return impl.NewIpsecSelectorArbiter(impl.ArbiterConfig{MaxSelectors: max})
}

func mustPropose(t *testing.T, a *impl.IpsecSelectorArbiter, spec impl.SelectorSpec) {
	t.Helper()
	if err := a.Propose(spec); err != nil {
		t.Fatalf("Propose(%q) failed: %v", spec.Name, err)
	}
}

func mustInstall(t *testing.T, a *impl.IpsecSelectorArbiter, name string) {
	t.Helper()
	if err := a.Install(name); err != nil {
		t.Fatalf("Install(%q) failed: %v", name, err)
	}
}

func baseSelector(name string) impl.SelectorSpec {
	return impl.SelectorSpec{
		Name:     name,
		SrcCIDR:  "10.0.0.0/24",
		DstCIDR:  "10.1.0.0/24",
		Protocol: 6,
		SrcPorts: impl.PortRange{From: 1000, To: 2000},
		DstPorts: impl.PortRange{From: 443, To: 443},
	}
}

func TestProposeValidatesSelector(t *testing.T) {
	a := newArbiter(8)
	bad := []impl.SelectorSpec{
		{Name: " ", SrcCIDR: "10.0.0.0/24", DstCIDR: "10.1.0.0/24"},
		{Name: "bad-src", SrcCIDR: "10.0.0.0/33", DstCIDR: "10.1.0.0/24"},
		{Name: "bad-dst", SrcCIDR: "10.0.0.0/24", DstCIDR: "not-a-prefix"},
		{Name: "bad-proto", SrcCIDR: "10.0.0.0/24", DstCIDR: "10.1.0.0/24", Protocol: 300},
		{Name: "open-from", SrcCIDR: "10.0.0.0/24", DstCIDR: "10.1.0.0/24", SrcPorts: impl.PortRange{From: 0, To: 100}},
		{Name: "inverted", SrcCIDR: "10.0.0.0/24", DstCIDR: "10.1.0.0/24", DstPorts: impl.PortRange{From: 200, To: 100}},
		{Name: "too-high", SrcCIDR: "10.0.0.0/24", DstCIDR: "10.1.0.0/24", DstPorts: impl.PortRange{From: 40000, To: 70000}},
	}
	for _, spec := range bad {
		if err := a.Propose(spec); !errors.Is(err, impl.ErrInvalidSelector) {
			t.Fatalf("Propose(%q) error = %v, want ErrInvalidSelector", spec.Name, err)
		}
	}
	if stats := a.Stats(); stats.Proposed != 0 || stats.Installed != 0 {
		t.Fatalf("stats after invalid proposals = %+v, want empty arbiter", stats)
	}
	mustPropose(t, a, baseSelector("good"))
	info, ok := a.Lookup("good")
	if !ok || info.Installed || info.Spec.Name != "good" {
		t.Fatalf("Lookup = %+v/%v, want a proposed selector named good", info, ok)
	}
}

func TestProposeRejectsDuplicateName(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("dup"))
	if err := a.Propose(baseSelector("dup")); !errors.Is(err, impl.ErrSelectorExists) {
		t.Fatalf("duplicate proposal error = %v, want ErrSelectorExists", err)
	}
	if stats := a.Stats(); stats.Proposed != 1 {
		t.Fatalf("stats = %+v, want one proposed selector", stats)
	}
}

func TestProposeEnforcesSelectorBudget(t *testing.T) {
	a := newArbiter(2)
	mustPropose(t, a, baseSelector("one"))
	mustPropose(t, a, baseSelector("two"))
	if err := a.Propose(baseSelector("three")); !errors.Is(err, impl.ErrSelectorBudget) {
		t.Fatalf("over-budget proposal error = %v, want ErrSelectorBudget", err)
	}
	mustInstall(t, a, "one")
	if err := a.Propose(baseSelector("three")); !errors.Is(err, impl.ErrSelectorBudget) {
		t.Fatalf("budget after install error = %v, want ErrSelectorBudget", err)
	}
	if err := a.Withdraw("two"); err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	mustPropose(t, a, baseSelector("three"))
	if stats := a.Stats(); stats.Installed != 1 || stats.Proposed != 1 {
		t.Fatalf("stats after budget release = %+v, want one installed and one proposed", stats)
	}
}

func TestInstallRequiresProposal(t *testing.T) {
	a := newArbiter(8)
	if err := a.Install("missing"); !errors.Is(err, impl.ErrSelectorNotFound) {
		t.Fatalf("install unknown error = %v, want ErrSelectorNotFound", err)
	}
	if err := a.Install(" "); !errors.Is(err, impl.ErrSelectorNotFound) {
		t.Fatalf("install blank name error = %v, want ErrSelectorNotFound", err)
	}
	mustPropose(t, a, baseSelector("web"))
	mustInstall(t, a, "web")
	if err := a.Install("web"); !errors.Is(err, impl.ErrAlreadyInstalled) {
		t.Fatalf("second install error = %v, want ErrAlreadyInstalled", err)
	}
	info, ok := a.Lookup("web")
	if !ok || !info.Installed {
		t.Fatalf("Lookup after install = %+v/%v, want installed", info, ok)
	}
}

func TestInstallConcurrentAppliesOnce(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("web"))

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- a.Install("web")
		}()
	}
	wg.Wait()
	close(errs)
	applied := 0
	for err := range errs {
		if err == nil {
			applied++
			continue
		}
		if !errors.Is(err, impl.ErrAlreadyInstalled) {
			t.Fatalf("concurrent install error = %v, want ErrAlreadyInstalled", err)
		}
	}
	if applied != 1 {
		t.Fatalf("applied installs = %d, want exactly 1", applied)
	}
	if stats := a.Stats(); stats.Installed != 1 || stats.Proposed != 0 {
		t.Fatalf("stats after concurrent install = %+v, want one installed", stats)
	}
}

func TestSelectRequiresInstalledMatch(t *testing.T) {
	a := newArbiter(8)
	tuple := impl.FiveTuple{SrcAddr: "10.0.0.9", DstAddr: "10.1.0.9", Protocol: 6, SrcPort: 1500, DstPort: 443}
	if _, err := a.Select(tuple); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("select on empty arbiter error = %v, want ErrNoSelector", err)
	}
	mustPropose(t, a, baseSelector("web"))
	if _, err := a.Select(tuple); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("select with proposed-only selector error = %v, want ErrNoSelector", err)
	}
	mustInstall(t, a, "web")
	selection, err := a.Select(tuple)
	if err != nil {
		t.Fatalf("Select failed: %v", err)
	}
	if selection.Name != "web" || !selection.Installed {
		t.Fatalf("selection = %+v, want installed web", selection)
	}
}

func TestSelectMatchesProtocolAndPorts(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("web"))
	mustInstall(t, a, "web")
	ok := impl.FiveTuple{SrcAddr: "10.0.0.9", DstAddr: "10.1.0.9", Protocol: 6, SrcPort: 1500, DstPort: 443}
	if _, err := a.Select(ok); err != nil {
		t.Fatalf("matching tuple failed: %v", err)
	}
	wrongProto := ok
	wrongProto.Protocol = 17
	if _, err := a.Select(wrongProto); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("wrong protocol error = %v, want ErrNoSelector", err)
	}
	wrongSrc := ok
	wrongSrc.SrcPort = 3000
	if _, err := a.Select(wrongSrc); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("wrong source port error = %v, want ErrNoSelector", err)
	}
	wrongDst := ok
	wrongDst.DstPort = 80
	if _, err := a.Select(wrongDst); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("wrong destination port error = %v, want ErrNoSelector", err)
	}
}

func TestSelectMatchesAddressPrefix(t *testing.T) {
	a := newArbiter(8)
	spec := impl.SelectorSpec{Name: "lan", SrcCIDR: "192.168.4.0/24", DstCIDR: "172.16.0.0/16"}
	mustPropose(t, a, spec)
	mustInstall(t, a, "lan")
	inside := impl.FiveTuple{SrcAddr: "192.168.4.7", DstAddr: "172.16.3.4", Protocol: 6, SrcPort: 1111, DstPort: 2222}
	if _, err := a.Select(inside); err != nil {
		t.Fatalf("inside tuple failed: %v", err)
	}
	outsideSrc := inside
	outsideSrc.SrcAddr = "192.168.5.7"
	if _, err := a.Select(outsideSrc); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("outside source error = %v, want ErrNoSelector", err)
	}
	outsideDst := inside
	outsideDst.DstAddr = "172.15.3.4"
	if _, err := a.Select(outsideDst); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("outside destination error = %v, want ErrNoSelector", err)
	}
}

func TestSelectRejectsMalformedTuple(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("web"))
	mustInstall(t, a, "web")
	bad := []impl.FiveTuple{
		{SrcAddr: "", DstAddr: "10.1.0.9", Protocol: 6, SrcPort: 1, DstPort: 443},
		{SrcAddr: "10.0.0.9", DstAddr: "bad-address", Protocol: 6, SrcPort: 1, DstPort: 443},
		{SrcAddr: "10.0.0.9", DstAddr: "10.1.0.9", Protocol: 300, SrcPort: 1, DstPort: 443},
		{SrcAddr: "10.0.0.9", DstAddr: "10.1.0.9", Protocol: 6, SrcPort: 70000, DstPort: 443},
	}
	for i, tuple := range bad {
		if _, err := a.Select(tuple); !errors.Is(err, impl.ErrInvalidTuple) {
			t.Fatalf("bad tuple %d error = %v, want ErrInvalidTuple", i, err)
		}
	}
}

func TestNarrowKeepsInstalledSelectorSubset(t *testing.T) {
	a := newArbiter(8)
	wide := impl.SelectorSpec{
		Name:     "web",
		SrcCIDR:  "10.0.0.0/16",
		DstCIDR:  "10.9.0.0/16",
		Protocol: 6,
		SrcPorts: impl.PortRange{From: 1000, To: 2000},
		DstPorts: impl.PortRange{From: 443, To: 443},
	}
	mustPropose(t, a, wide)
	mustInstall(t, a, "web")
	narrow := impl.SelectorSpec{
		Name:     "web",
		SrcCIDR:  "10.1.0.0/24",
		DstCIDR:  "10.9.7.0/24",
		Protocol: 6,
		SrcPorts: impl.PortRange{From: 1200, To: 1300},
		DstPorts: impl.PortRange{From: 443, To: 443},
	}
	if err := a.Narrow("web", narrow); err != nil {
		t.Fatalf("Narrow failed: %v", err)
	}
	info, ok := a.Lookup("web")
	if !ok || !info.Installed {
		t.Fatalf("Lookup after narrow = %+v/%v, want installed", info, ok)
	}
	if info.Spec.SrcCIDR != "10.1.0.0/24" || info.Spec.SrcPorts.From != 1200 || info.Spec.SrcPorts.To != 1300 {
		t.Fatalf("narrowed spec = %+v, want the inner prefix and port interval", info.Spec)
	}
	inner := impl.FiveTuple{SrcAddr: "10.1.0.9", DstAddr: "10.9.7.5", Protocol: 6, SrcPort: 1250, DstPort: 443}
	selection, err := a.Select(inner)
	if err != nil || selection.Name != "web" {
		t.Fatalf("select inside narrowed selector = %+v/%v, want web", selection, err)
	}
	outer := impl.FiveTuple{SrcAddr: "10.2.0.9", DstAddr: "10.9.7.5", Protocol: 6, SrcPort: 1250, DstPort: 443}
	if _, err := a.Select(outer); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("select outside narrowed selector error = %v, want ErrNoSelector", err)
	}
}

func TestNarrowRequiresInstalledSelector(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("web"))
	if err := a.Narrow("web", baseSelector("web")); !errors.Is(err, impl.ErrNotInstalled) {
		t.Fatalf("narrow proposed selector error = %v, want ErrNotInstalled", err)
	}
	if err := a.Narrow("missing", baseSelector("missing")); !errors.Is(err, impl.ErrSelectorNotFound) {
		t.Fatalf("narrow unknown selector error = %v, want ErrSelectorNotFound", err)
	}
	mustInstall(t, a, "web")
	invalid := baseSelector("web")
	invalid.SrcCIDR = "10.0.0.0/40"
	if err := a.Narrow("web", invalid); !errors.Is(err, impl.ErrInvalidSelector) {
		t.Fatalf("narrow invalid spec error = %v, want ErrInvalidSelector", err)
	}
	info, ok := a.Lookup("web")
	if !ok || info.Spec.SrcCIDR != "10.0.0.0/24" {
		t.Fatalf("selector after failed narrow = %+v/%v, want the original prefix", info, ok)
	}
}

func TestWithdrawRemovesAndFreesName(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("web"))
	mustInstall(t, a, "web")
	if err := a.Withdraw("web"); err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	if _, ok := a.Lookup("web"); ok {
		t.Fatal("withdrawn selector is still visible")
	}
	tuple := impl.FiveTuple{SrcAddr: "10.0.0.9", DstAddr: "10.1.0.9", Protocol: 6, SrcPort: 1500, DstPort: 443}
	if _, err := a.Select(tuple); !errors.Is(err, impl.ErrNoSelector) {
		t.Fatalf("select after withdraw error = %v, want ErrNoSelector", err)
	}
	mustPropose(t, a, baseSelector("web"))
	if stats := a.Stats(); stats.Proposed != 1 || stats.Installed != 0 || stats.Withdrawn != 1 {
		t.Fatalf("stats after name reuse = %+v, want one proposed and one withdrawn", stats)
	}
	if err := a.Withdraw("missing"); !errors.Is(err, impl.ErrSelectorNotFound) {
		t.Fatalf("withdraw unknown error = %v, want ErrSelectorNotFound", err)
	}
}

func TestStatsCountsSelectors(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("one"))
	mustPropose(t, a, baseSelector("two"))
	mustInstall(t, a, "one")
	if err := a.Withdraw("two"); err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	stats := a.Stats()
	if stats.Proposed != 0 || stats.Installed != 1 || stats.Withdrawn != 1 {
		t.Fatalf("stats = %+v, want no proposed, one installed and one withdrawn", stats)
	}
	mustPropose(t, a, baseSelector("three"))
	if stats := a.Stats(); stats.Proposed != 1 || stats.Installed != 1 || stats.Withdrawn != 1 {
		t.Fatalf("stats after proposal = %+v, want one of each", stats)
	}
}

func TestSnapshotRestorePreservesSelectors(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("draft"))
	mustPropose(t, a, baseSelector("web"))
	mustInstall(t, a, "web")
	narrow := baseSelector("web")
	narrow.SrcCIDR = "10.0.0.128/25"
	narrow.SrcPorts = impl.PortRange{From: 1400, To: 1500}
	if err := a.Narrow("web", narrow); err != nil {
		t.Fatalf("Narrow failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	info, ok := restored.Lookup("web")
	if !ok || !info.Installed || info.Spec.SrcCIDR != "10.0.0.128/25" {
		t.Fatalf("restored web = %+v/%v, want the narrowed installed selector", info, ok)
	}
	info, ok = restored.Lookup("draft")
	if !ok || info.Installed {
		t.Fatalf("restored draft = %+v/%v, want a proposed selector", info, ok)
	}
	tuple := impl.FiveTuple{SrcAddr: "10.0.0.200", DstAddr: "10.1.0.9", Protocol: 6, SrcPort: 1450, DstPort: 443}
	selection, err := restored.Select(tuple)
	if err != nil || selection.Name != "web" {
		t.Fatalf("select after restore = %+v/%v, want web", selection, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newArbiter(8)
	mustPropose(t, a, baseSelector("web"))
	mustInstall(t, a, "web")
	before := a.Stats()
	for _, payload := range [][]byte{nil, []byte("not-a-snapshot"), []byte("{}")} {
		if err := a.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", string(payload), err)
		}
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", after, before)
	}
	info, ok := a.Lookup("web")
	if !ok || !info.Installed {
		t.Fatalf("selector after failed restore = %+v/%v, want installed web", info, ok)
	}
}
