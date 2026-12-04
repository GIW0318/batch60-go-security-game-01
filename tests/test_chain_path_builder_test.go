package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-net-10"
)

const chainNow int64 = 1000

func newChainBuilder(maxDepth int) *impl.ChainPathBuilder {
	b := impl.NewChainPathBuilder(impl.ChainConfig{MaxDepth: maxDepth})
	b.SetNow(chainNow)
	return b
}

func chainCert(id, subject, issuer, key string, notBefore, notAfter int64) impl.Certificate {
	return impl.Certificate{
		ID:        id,
		Subject:   subject,
		Issuer:    issuer,
		KeyID:     key,
		NotBefore: notBefore,
		NotAfter:  notAfter,
	}
}

func mustAddCert(t *testing.T, b *impl.ChainPathBuilder, cert impl.Certificate) {
	t.Helper()
	if err := b.AddCertificate(cert); err != nil {
		t.Fatalf("AddCertificate(%q) failed: %v", cert.ID, err)
	}
}

func mustAnchors(t *testing.T, b *impl.ChainPathBuilder, ids ...string) {
	t.Helper()
	if err := b.SetTrustAnchors(ids); err != nil {
		t.Fatalf("SetTrustAnchors(%v) failed: %v", ids, err)
	}
}

func TestAddCertificateValidatesAndRejectsDuplicates(t *testing.T) {
	b := newChainBuilder(4)
	if err := b.AddCertificate(impl.Certificate{}); !errors.Is(err, impl.ErrInvalidCertificate) {
		t.Fatalf("empty certificate error = %v, want ErrInvalidCertificate", err)
	}
	if err := b.AddCertificate(chainCert("leaf", "leaf", "root", "k1", chainNow, chainNow)); !errors.Is(err, impl.ErrInvalidCertificate) {
		t.Fatalf("empty validity error = %v, want ErrInvalidCertificate", err)
	}
	if err := b.AddCertificate(chainCert("leaf", " ", "root", "k1", chainNow-10, chainNow+10)); !errors.Is(err, impl.ErrInvalidCertificate) {
		t.Fatalf("blank subject error = %v, want ErrInvalidCertificate", err)
	}
	valid := chainCert("leaf", "leaf", "root", "k1", chainNow-10, chainNow+10)
	if err := b.AddCertificate(valid); err != nil {
		t.Fatalf("AddCertificate failed: %v", err)
	}
	if err := b.AddCertificate(valid); !errors.Is(err, impl.ErrCertificateExists) {
		t.Fatalf("duplicate certificate error = %v, want ErrCertificateExists", err)
	}
	if got := b.Config().MaxDepth; got != 4 {
		t.Fatalf("Config MaxDepth = %d, want 4", got)
	}
}

func TestBuildChainsRequiresKnownLeaf(t *testing.T) {
	b := newChainBuilder(4)
	if _, err := b.BuildChains(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank leaf error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.BuildChains("leaf-ghost"); !errors.Is(err, impl.ErrCertificateNotFound) {
		t.Fatalf("unknown leaf error = %v, want ErrCertificateNotFound", err)
	}
	mustAddCert(t, b, chainCert("leaf", "leaf", "root", "k1", chainNow-10, chainNow+10))
	if _, err := b.BuildChains("leaf"); !errors.Is(err, impl.ErrNoValidChain) {
		t.Fatalf("anchorless error = %v, want ErrNoValidChain", err)
	}
}

func TestBuildChainsSingleAnchor(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	chains, err := b.BuildChains("root")
	if err != nil || len(chains) != 1 {
		t.Fatalf("BuildChains = %v/%v, want one chain", chains, err)
	}
	if len(chains[0].IDs) != 1 || chains[0].IDs[0] != "root" || chains[0].Root != "root" {
		t.Fatalf("single chain = %+v, want one root", chains[0])
	}
	selected, err := b.SelectChain("root")
	if err != nil || len(selected.IDs) != 1 || selected.IDs[0] != "root" {
		t.Fatalf("SelectChain = %+v/%v, want root", selected, err)
	}
	if err := b.ValidateChain([]string{"root"}); err != nil {
		t.Fatalf("ValidateChain(root) failed: %v", err)
	}
}

func TestBuildChainsLeafToRoot(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	chains, err := b.BuildChains("leaf")
	if err != nil || len(chains) != 1 {
		t.Fatalf("BuildChains = %v/%v, want one chain", chains, err)
	}
	chain := chains[0]
	if strings.Join(chain.IDs, ">") != "leaf>int>root" {
		t.Fatalf("chain order = %v, want leaf>int>root", chain.IDs)
	}
	if chain.Leaf != "leaf" || chain.Root != "root" {
		t.Fatalf("chain endpoints = %q/%q, want leaf/root", chain.Leaf, chain.Root)
	}
	if err := b.ValidateChain(chain.IDs); err != nil {
		t.Fatalf("ValidateChain failed: %v", err)
	}
	stats := b.Stats()
	if stats.Certificates != 3 || stats.TrustAnchors != 1 || stats.Builds != 1 || stats.Selections != 0 {
		t.Fatalf("stats = %+v, want 3 certs, 1 anchor, 1 build and 0 selections", stats)
	}
	if _, err := b.SelectChain("leaf"); err != nil {
		t.Fatalf("SelectChain failed: %v", err)
	}
	if stats := b.Stats(); stats.Builds != 1 || stats.Selections != 1 {
		t.Fatalf("stats after select = %+v, want one build and one selection", stats)
	}
}

func TestBuildChainsExcludesInvalidCertificates(t *testing.T) {
	expired := newChainBuilder(4)
	mustAddCert(t, expired, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, expired, chainCert("int", "int", "root", "ki", chainNow-20, chainNow))
	mustAddCert(t, expired, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, expired, "root")
	if _, err := expired.BuildChains("leaf"); !errors.Is(err, impl.ErrNoValidChain) {
		t.Fatalf("expired intermediate error = %v, want ErrNoValidChain", err)
	}

	future := newChainBuilder(4)
	mustAddCert(t, future, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, future, chainCert("int", "int", "root", "ki", chainNow+1, chainNow+10))
	mustAddCert(t, future, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, future, "root")
	if _, err := future.BuildChains("leaf"); !errors.Is(err, impl.ErrNoValidChain) {
		t.Fatalf("future intermediate error = %v, want ErrNoValidChain", err)
	}
}

func TestBuildChainsRespectsMaxDepth(t *testing.T) {
	short := newChainBuilder(2)
	mustAddCert(t, short, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, short, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, short, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, short, "root")
	if _, err := short.BuildChains("leaf"); !errors.Is(err, impl.ErrNoValidChain) {
		t.Fatalf("depth 2 error = %v, want ErrNoValidChain", err)
	}

	deep := newChainBuilder(3)
	mustAddCert(t, deep, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, deep, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, deep, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, deep, "root")
	chains, err := deep.BuildChains("leaf")
	if err != nil || len(chains) != 1 || len(chains[0].IDs) != 3 {
		t.Fatalf("depth 3 chains = %v/%v, want one three-cert chain", chains, err)
	}
}

func TestSelectChainPrefersShortest(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int-short", "int", "root", "ks", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int-long", "int", "root", "kb", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "int-short", "root")
	chains, err := b.BuildChains("leaf")
	if err != nil || len(chains) != 2 {
		t.Fatalf("BuildChains = %v/%v, want two chains", chains, err)
	}
	selected, err := b.SelectChain("leaf")
	if err != nil {
		t.Fatalf("SelectChain failed: %v", err)
	}
	if strings.Join(selected.IDs, ">") != "leaf>int-short" {
		t.Fatalf("selected chain = %v, want leaf>int-short", selected.IDs)
	}
}

func TestSelectChainDeterministicTie(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int-b", "int", "root", "kb", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int-a", "int", "root", "ka", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	chains, err := b.BuildChains("leaf")
	if err != nil || len(chains) != 2 {
		t.Fatalf("BuildChains = %v/%v, want two chains", chains, err)
	}
	if strings.Join(chains[0].IDs, ">") != "leaf>int-a>root" {
		t.Fatalf("first chain = %v, want leaf>int-a>root", chains[0].IDs)
	}
	selected, err := b.SelectChain("leaf")
	if err != nil || strings.Join(selected.IDs, ">") != "leaf>int-a>root" {
		t.Fatalf("selected chain = %v/%v, want leaf>int-a>root", selected.IDs, err)
	}
}

func TestSetTrustAnchorsReplacesAndValidates(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("alt", "alt", "alt", "ka", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root", "root")
	anchors := b.TrustAnchors()
	if len(anchors) != 1 || anchors[0] != "root" {
		t.Fatalf("anchors = %v, want [root]", anchors)
	}
	anchors[0] = "mutated"
	if got := b.TrustAnchors(); len(got) != 1 || got[0] != "root" {
		t.Fatalf("anchors after caller mutation = %v, want [root]", got)
	}
	if err := b.SetTrustAnchors([]string{"ghost"}); !errors.Is(err, impl.ErrCertificateNotFound) {
		t.Fatalf("unknown anchor error = %v, want ErrCertificateNotFound", err)
	}
	if err := b.SetTrustAnchors([]string{" "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank anchor error = %v, want ErrInvalidRequest", err)
	}
	mustAnchors(t, b, "alt")
	if got := b.TrustAnchors(); len(got) != 1 || got[0] != "alt" {
		t.Fatalf("replaced anchors = %v, want [alt]", got)
	}
}

func TestRemoveCertificateBreaksChainAndAnchor(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	if _, err := b.BuildChains("leaf"); err != nil {
		t.Fatalf("initial BuildChains failed: %v", err)
	}
	if err := b.RemoveCertificate("int"); err != nil {
		t.Fatalf("RemoveCertificate(int) failed: %v", err)
	}
	if _, err := b.BuildChains("leaf"); !errors.Is(err, impl.ErrNoValidChain) {
		t.Fatalf("chain after removal error = %v, want ErrNoValidChain", err)
	}
	if err := b.RemoveCertificate("int"); !errors.Is(err, impl.ErrCertificateNotFound) {
		t.Fatalf("second removal error = %v, want ErrCertificateNotFound", err)
	}
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	if _, err := b.BuildChains("leaf"); err != nil {
		t.Fatalf("chain after re-add failed: %v", err)
	}
	if err := b.RemoveCertificate("root"); err != nil {
		t.Fatalf("RemoveCertificate(root) failed: %v", err)
	}
	if stats := b.Stats(); stats.TrustAnchors != 0 {
		t.Fatalf("anchors after root removal = %d, want 0", stats.TrustAnchors)
	}
	if _, err := b.BuildChains("leaf"); !errors.Is(err, impl.ErrNoValidChain) {
		t.Fatalf("chain after anchor removal error = %v, want ErrNoValidChain", err)
	}
}

func TestValidateChainChecksSequence(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	if err := b.ValidateChain(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty sequence error = %v, want ErrInvalidRequest", err)
	}
	if err := b.ValidateChain([]string{"leaf-ghost"}); !errors.Is(err, impl.ErrCertificateNotFound) {
		t.Fatalf("unknown sequence error = %v, want ErrCertificateNotFound", err)
	}
	if err := b.ValidateChain([]string{"int", "leaf", "root"}); !errors.Is(err, impl.ErrChainInvalid) {
		t.Fatalf("reversed sequence error = %v, want ErrChainInvalid", err)
	}
	if err := b.ValidateChain([]string{"leaf", "int"}); !errors.Is(err, impl.ErrChainInvalid) {
		t.Fatalf("unanchored sequence error = %v, want ErrChainInvalid", err)
	}
	if err := b.ValidateChain([]string{"leaf", "int", "root"}); err != nil {
		t.Fatalf("valid sequence rejected: %v", err)
	}

	expired := newChainBuilder(4)
	mustAddCert(t, expired, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, expired, chainCert("int", "int", "root", "ki", chainNow-20, chainNow))
	mustAddCert(t, expired, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, expired, "root")
	if err := expired.ValidateChain([]string{"leaf", "int", "root"}); !errors.Is(err, impl.ErrCertificateExpired) {
		t.Fatalf("expired sequence error = %v, want ErrCertificateExpired", err)
	}
}

func TestConcurrentAddAndBuild(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		if i%2 == 0 {
			id := "extra-" + string(rune('a'+i))
			go func() {
				defer wg.Done()
				errs <- b.AddCertificate(chainCert(id, id, "root", "ke", chainNow-10, chainNow+10))
			}()
			continue
		}
		go func() {
			defer wg.Done()
			chains, err := b.BuildChains("leaf")
			if err != nil {
				errs <- err
				return
			}
			if len(chains) != 1 || strings.Join(chains[0].IDs, ">") != "leaf>int>root" {
				errs <- errors.New("unexpected chain")
				return
			}
			errs <- nil
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent add or build error = %v", err)
		}
	}
	if stats := b.Stats(); stats.Certificates == 0 {
		t.Fatalf("stats after concurrent work = %+v, want certificates", stats)
	}
}

func TestSnapshotRestorePreservesChainsAndClock(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+500))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	first, err := b.BuildChains("leaf")
	if err != nil || len(first) != 1 {
		t.Fatalf("initial BuildChains = %v/%v, want one chain", first, err)
	}
	before := b.Stats()
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newChainBuilder(4)
	restored.SetNow(chainNow + 2000)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	after, err := restored.BuildChains("leaf")
	if err != nil || len(after) != 1 || strings.Join(after[0].IDs, ">") != "leaf>int>root" {
		t.Fatalf("restored BuildChains = %v/%v, want the original chain", after, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	b := newChainBuilder(4)
	mustAddCert(t, b, chainCert("leaf", "leaf", "root", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	if _, err := b.BuildChains("leaf"); err != nil {
		t.Fatalf("initial BuildChains failed: %v", err)
	}
	before := b.Stats()
	if err := b.Restore([]byte("not-a-chain-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if b.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", b.Stats(), before)
	}
	chains, err := b.BuildChains("leaf")
	if err != nil || len(chains) != 1 {
		t.Fatalf("BuildChains after bad restore = %v/%v, want one chain", chains, err)
	}
}

func TestStatsReportsCertificateAndBuildCounts(t *testing.T) {
	b := newChainBuilder(4)
	if stats := b.Stats(); stats.Certificates != 0 || stats.TrustAnchors != 0 || stats.Builds != 0 {
		t.Fatalf("empty stats = %+v, want zeroes", stats)
	}
	mustAddCert(t, b, chainCert("leaf", "leaf", "int", "kl", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("int", "int", "root", "ki", chainNow-10, chainNow+10))
	mustAddCert(t, b, chainCert("root", "root", "root", "kr", chainNow-10, chainNow+10))
	mustAnchors(t, b, "root")
	if _, err := b.BuildChains("leaf"); err != nil {
		t.Fatalf("BuildChains failed: %v", err)
	}
	if _, err := b.SelectChain("leaf"); err != nil {
		t.Fatalf("SelectChain failed: %v", err)
	}
	stats := b.Stats()
	if stats.Certificates != 3 || stats.TrustAnchors != 1 || stats.Builds != 1 || stats.Selections != 1 {
		t.Fatalf("stats = %+v, want 3 certs, 1 anchor, 1 build, 1 selection", stats)
	}
}
