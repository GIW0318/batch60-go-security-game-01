package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-06"
)

func newArbiter() *impl.AclInheritanceArbiter {
	return impl.NewAclInheritanceArbiter()
}

func mustCreateDir(t *testing.T, a *impl.AclInheritanceArbiter, path, parent, owner, group string) {
	t.Helper()
	if err := a.CreateDir(path, parent, owner, group); err != nil {
		t.Fatalf("CreateDir(%q, %q) failed: %v", path, parent, err)
	}
}

func mustCreateFile(t *testing.T, a *impl.AclInheritanceArbiter, path, parent, owner, group string) {
	t.Helper()
	if err := a.CreateFile(path, parent, owner, group); err != nil {
		t.Fatalf("CreateFile(%q, %q) failed: %v", path, parent, err)
	}
}

func baseDirACL() []impl.AclEntry {
	return []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "group", Perms: "rx"},
		{Tag: "other", Perms: "rx"},
	}
}

func baseFileACL() []impl.AclEntry {
	return []impl.AclEntry{
		{Tag: "user", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "other", Perms: "r"},
	}
}

func inheritedACL() []impl.AclEntry {
	return []impl.AclEntry{
		{Tag: "user", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "other", Perms: "r"},
	}
}

func wholeACL() []impl.AclEntry {
	return []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "group", Perms: "rx"},
		{Tag: "other", Perms: "r"},
	}
}

func TestCreateDirValidatesParentAndPath(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/a", "/", "alice", "staff")
	if err := a.CreateDir("/a", "/", "bob", "staff"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("duplicate dir error = %v, want ErrPathExists", err)
	}
	if err := a.CreateDir("/missing/x", "/missing", "bob", "staff"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing parent error = %v, want ErrPathNotFound", err)
	}
	if err := a.CreateDir("a", "/", "bob", "staff"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative path error = %v, want ErrInvalidRequest", err)
	}
	if err := a.CreateDir("/a/b", "/", "bob", "staff"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("parent mismatch error = %v, want ErrInvalidRequest", err)
	}
	if err := a.CreateDir("/c", "/", "   ", "staff"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	mustCreateFile(t, a, "/f", "/", "bob", "staff")
	if err := a.CreateDir("/f/x", "/f", "bob", "staff"); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file parent error = %v, want ErrNotDir", err)
	}
}

func TestCreateFileRules(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	mustCreateFile(t, a, "/d/f", "/d", "bob", "staff")
	if err := a.CreateFile("/d/f", "/d", "bob", "staff"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("duplicate file error = %v, want ErrPathExists", err)
	}
	if err := a.CreateFile("/nope/f", "/nope", "bob", "staff"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing parent error = %v, want ErrPathNotFound", err)
	}
	if err := a.CreateFile("/d/g", "/d", "bob", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank group error = %v, want ErrInvalidRequest", err)
	}
	if err := a.CreateFile("/d", "/d", "bob", "staff"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("existing dir error = %v, want ErrPathExists", err)
	}
	if err := a.CreateFile("/d/h", "/", "bob", "staff"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("parent mismatch error = %v, want ErrInvalidRequest", err)
	}
}

func TestRootAndBaseAcls(t *testing.T) {
	a := newArbiter()
	access, err := a.GetAccess("/")
	if err != nil {
		t.Fatalf("GetAccess(/) failed: %v", err)
	}
	if want := baseDirACL(); !reflect.DeepEqual(access, want) {
		t.Fatalf("root access = %+v, want %+v", access, want)
	}
	def, err := a.GetDefault("/")
	if err != nil {
		t.Fatalf("GetDefault(/) failed: %v", err)
	}
	if len(def) != 0 {
		t.Fatalf("root default = %+v, want none", def)
	}
	stats := a.Stats()
	if stats.Dirs != 1 || stats.Files != 0 || stats.Defaults != 0 || stats.Checks != 0 {
		t.Fatalf("stats = %+v, want one dir and no checks", stats)
	}
}

func TestInheritDefaultAclOnFile(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	def := inheritedACL()
	if err := a.SetDefault("/d", def); err != nil {
		t.Fatalf("SetDefault failed: %v", err)
	}
	mustCreateFile(t, a, "/d/f", "/d", "bob", "staff")
	access, err := a.GetAccess("/d/f")
	if err != nil {
		t.Fatalf("GetAccess(/d/f) failed: %v", err)
	}
	if !reflect.DeepEqual(access, def) {
		t.Fatalf("inherited access = %+v, want %+v", access, def)
	}
	if _, err := a.GetDefault("/d/f"); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file default error = %v, want ErrNotDir", err)
	}
	ok, err := a.CheckAccess("/d/f", "bob", nil, "rw")
	if err != nil || !ok {
		t.Fatalf("owner read-write check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d/f", "bob", nil, "x")
	if err != nil {
		t.Fatalf("owner execute check failed: %v", err)
	}
	if ok {
		t.Fatal("owner execute check succeeded, want false")
	}
}

func TestInheritDefaultAclOnDirectory(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	def := inheritedACL()
	if err := a.SetDefault("/d", def); err != nil {
		t.Fatalf("SetDefault failed: %v", err)
	}
	mustCreateDir(t, a, "/d/sub", "/d", "carol", "staff")
	access, err := a.GetAccess("/d/sub")
	if err != nil {
		t.Fatalf("GetAccess(/d/sub) failed: %v", err)
	}
	if !reflect.DeepEqual(access, def) {
		t.Fatalf("child access = %+v, want %+v", access, def)
	}
	inherited, err := a.GetDefault("/d/sub")
	if err != nil {
		t.Fatalf("GetDefault(/d/sub) failed: %v", err)
	}
	if !reflect.DeepEqual(inherited, def) {
		t.Fatalf("child default = %+v, want %+v", inherited, def)
	}
}

func TestNoDefaultUsesBaseAcls(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/plain", "/", "alice", "staff")
	access, err := a.GetAccess("/plain")
	if err != nil {
		t.Fatalf("GetAccess(/plain) failed: %v", err)
	}
	if want := baseDirACL(); !reflect.DeepEqual(access, want) {
		t.Fatalf("plain dir access = %+v, want %+v", access, want)
	}
	def, err := a.GetDefault("/plain")
	if err != nil {
		t.Fatalf("GetDefault(/plain) failed: %v", err)
	}
	if len(def) != 0 {
		t.Fatalf("plain dir default = %+v, want none", def)
	}
	mustCreateFile(t, a, "/plain/f", "/plain", "bob", "staff")
	fileAccess, err := a.GetAccess("/plain/f")
	if err != nil {
		t.Fatalf("GetAccess(/plain/f) failed: %v", err)
	}
	if want := baseFileACL(); !reflect.DeepEqual(fileAccess, want) {
		t.Fatalf("plain file access = %+v, want %+v", fileAccess, want)
	}
}

func TestSetAccessValidatesEntries(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	cases := []struct {
		name    string
		entries []impl.AclEntry
	}{
		{
			name: "missing other",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "rw"},
				{Tag: "group", Perms: "r"},
			},
		},
		{
			name: "duplicate user",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "rw"},
				{Tag: "user", Perms: "r"},
				{Tag: "group", Perms: "r"},
				{Tag: "other", Perms: "r"},
			},
		},
		{
			name: "unknown tag",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "rw"},
				{Tag: "group", Perms: "r"},
				{Tag: "other", Perms: "r"},
				{Tag: "role", Perms: "r"},
			},
		},
		{
			name: "unordered perms",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "xr"},
				{Tag: "group", Perms: "r"},
				{Tag: "other", Perms: "r"},
			},
		},
		{
			name: "invalid perm char",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "rz"},
				{Tag: "group", Perms: "r"},
				{Tag: "other", Perms: "r"},
			},
		},
		{
			name: "blank qualifier",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "rw"},
				{Tag: "group", Perms: "r"},
				{Tag: "named_user", Qualifier: " ", Perms: "r"},
				{Tag: "other", Perms: "r"},
			},
		},
		{
			name: "duplicate named entry",
			entries: []impl.AclEntry{
				{Tag: "user", Perms: "rw"},
				{Tag: "group", Perms: "r"},
				{Tag: "named_user", Qualifier: "carol", Perms: "r"},
				{Tag: "named_user", Qualifier: "carol", Perms: "w"},
				{Tag: "other", Perms: "r"},
			},
		},
	}
	for _, tc := range cases {
		if err := a.SetAccess("/d", tc.entries); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("%s error = %v, want ErrInvalidRequest", tc.name, err)
		}
	}
	if err := a.SetAccess("/missing", wholeACL()); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing path error = %v, want ErrPathNotFound", err)
	}
	if access, err := a.GetAccess("/d"); err != nil || !reflect.DeepEqual(access, baseDirACL()) {
		t.Fatalf("access after rejected sets = %+v/%v, want the base dir acl", access, err)
	}
}

func TestSetAccessCanonicalizesEntries(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	entries := []impl.AclEntry{
		{Tag: "other", Perms: "r"},
		{Tag: "named_group", Qualifier: "dev", Perms: "r"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "group", Perms: "rx"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "user", Perms: "rwx"},
	}
	if err := a.SetAccess("/d", entries); err != nil {
		t.Fatalf("SetAccess failed: %v", err)
	}
	want := []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "group", Perms: "rx"},
		{Tag: "named_group", Qualifier: "dev", Perms: "r"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "other", Perms: "r"},
	}
	got, err := a.GetAccess("/d")
	if err != nil {
		t.Fatalf("GetAccess failed: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("canonical access = %+v, want %+v", got, want)
	}
}

func TestSetAccessComputesMask(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	entries := []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "group", Perms: "r"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "named_group", Qualifier: "dev", Perms: "x"},
		{Tag: "other", Perms: ""},
	}
	if err := a.SetAccess("/d", entries); err != nil {
		t.Fatalf("SetAccess failed: %v", err)
	}
	want := []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "named_group", Qualifier: "dev", Perms: "x"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "other", Perms: ""},
	}
	got, err := a.GetAccess("/d")
	if err != nil {
		t.Fatalf("GetAccess failed: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("computed mask access = %+v, want %+v", got, want)
	}
}

func TestDefaultEntriesOnlyOnDirectories(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	mustCreateFile(t, a, "/d/f", "/d", "bob", "staff")
	if err := a.SetDefault("/d/f", wholeACL()); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file default error = %v, want ErrNotDir", err)
	}
	def := inheritedACL()
	if err := a.SetDefault("/d", def); err != nil {
		t.Fatalf("SetDefault failed: %v", err)
	}
	got, err := a.GetDefault("/d")
	if err != nil {
		t.Fatalf("GetDefault failed: %v", err)
	}
	if !reflect.DeepEqual(got, def) {
		t.Fatalf("default entries = %+v, want %+v", got, def)
	}
	if err := a.RemoveDefault("/d"); err != nil {
		t.Fatalf("RemoveDefault failed: %v", err)
	}
	empty, err := a.GetDefault("/d")
	if err != nil {
		t.Fatalf("GetDefault after removal failed: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("default after removal = %+v, want none", empty)
	}
	if err := a.RemoveDefault("/d"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("second removal error = %v, want ErrInvalidRequest", err)
	}
	if err := a.SetDefault("/missing", def); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing default error = %v, want ErrPathNotFound", err)
	}
}

func TestCheckAccessOwnerAndOther(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	entries := []impl.AclEntry{
		{Tag: "user", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "other", Perms: "r"},
	}
	if err := a.SetAccess("/d", entries); err != nil {
		t.Fatalf("SetAccess failed: %v", err)
	}
	ok, err := a.CheckAccess("/d", "alice", nil, "rw")
	if err != nil || !ok {
		t.Fatalf("owner check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d", "alice", nil, "x")
	if err != nil {
		t.Fatalf("owner execute check failed: %v", err)
	}
	if ok {
		t.Fatal("owner execute check succeeded, want false")
	}
	ok, err = a.CheckAccess("/d", "guest", nil, "r")
	if err != nil || !ok {
		t.Fatalf("other read check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d", "guest", nil, "w")
	if err != nil {
		t.Fatalf("other write check failed: %v", err)
	}
	if ok {
		t.Fatal("other write check succeeded, want false")
	}
	if _, err := a.CheckAccess("/d", " ", nil, "r"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.CheckAccess("/d", "alice", nil, "rwz"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid want error = %v, want ErrInvalidRequest", err)
	}
}

func TestCheckAccessNamedUserAndGroups(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/d", "/", "alice", "staff")
	entries := []impl.AclEntry{
		{Tag: "user", Perms: "rw"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "named_group", Qualifier: "dev", Perms: "x"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "other", Perms: "r"},
	}
	if err := a.SetAccess("/d", entries); err != nil {
		t.Fatalf("SetAccess failed: %v", err)
	}
	ok, err := a.CheckAccess("/d", "carol", nil, "rw")
	if err != nil || !ok {
		t.Fatalf("named user check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d", "carol", nil, "x")
	if err != nil {
		t.Fatalf("named user execute check failed: %v", err)
	}
	if ok {
		t.Fatal("named user execute check succeeded, want false")
	}
	ok, err = a.CheckAccess("/d", "dave", []string{"staff", "dev"}, "rx")
	if err != nil || !ok {
		t.Fatalf("named group check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d", "dave", []string{"staff", "dev"}, "w")
	if err != nil {
		t.Fatalf("named group write check failed: %v", err)
	}
	if ok {
		t.Fatal("named group write check succeeded, want false")
	}
	ok, err = a.CheckAccess("/d", "erin", nil, "r")
	if err != nil || !ok {
		t.Fatalf("other check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d", "frank", []string{"staff"}, "r")
	if err != nil || !ok {
		t.Fatalf("owning group check = %v/%v, want true", ok, err)
	}
	ok, err = a.CheckAccess("/d", "frank", []string{"staff"}, "rx")
	if err != nil {
		t.Fatalf("owning group execute check failed: %v", err)
	}
	if ok {
		t.Fatal("owning group execute check succeeded, want false")
	}
}

func TestConcurrentCreateFiles(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/files", "/", "alice", "staff")
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if err := a.CreateFile(fmt.Sprintf("/files/f%d", n), "/files", "bob", "staff"); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent CreateFile error = %v", err)
	}
	if stats := a.Stats(); stats.Files != workers {
		t.Fatalf("files = %d, want %d", stats.Files, workers)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/a", "/", "alice", "staff")
	def := inheritedACL()
	if err := a.SetDefault("/a", def); err != nil {
		t.Fatalf("SetDefault failed: %v", err)
	}
	mustCreateDir(t, a, "/a/sub", "/a", "carol", "staff")
	mustCreateFile(t, a, "/a/f", "/a", "bob", "staff")
	custom := []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "other", Perms: "r"},
	}
	if err := a.SetAccess("/a/f", custom); err != nil {
		t.Fatalf("SetAccess failed: %v", err)
	}
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	fileAccess, err := restored.GetAccess("/a/f")
	if err != nil {
		t.Fatalf("restored file access failed: %v", err)
	}
	wantCustom := []impl.AclEntry{
		{Tag: "user", Perms: "rwx"},
		{Tag: "named_user", Qualifier: "carol", Perms: "rw"},
		{Tag: "group", Perms: "r"},
		{Tag: "mask", Perms: "rwx"},
		{Tag: "other", Perms: "r"},
	}
	if !reflect.DeepEqual(fileAccess, wantCustom) {
		t.Fatalf("restored file access = %+v, want %+v", fileAccess, wantCustom)
	}
	subAccess, err := restored.GetAccess("/a/sub")
	if err != nil {
		t.Fatalf("restored sub access failed: %v", err)
	}
	if !reflect.DeepEqual(subAccess, def) {
		t.Fatalf("restored sub access = %+v, want %+v", subAccess, def)
	}
	restoredDefault, err := restored.GetDefault("/a")
	if err != nil {
		t.Fatalf("restored default failed: %v", err)
	}
	if !reflect.DeepEqual(restoredDefault, def) {
		t.Fatalf("restored default = %+v, want %+v", restoredDefault, def)
	}
	ok, err := restored.CheckAccess("/a/f", "carol", nil, "rw")
	if err != nil || !ok {
		t.Fatalf("restored check = %v/%v, want true", ok, err)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	a := newArbiter()
	mustCreateDir(t, a, "/a", "/", "alice", "staff")
	before := a.Stats()
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	access, err := a.GetAccess("/a")
	if err != nil {
		t.Fatalf("GetAccess after bad restore failed: %v", err)
	}
	if want := baseDirACL(); !reflect.DeepEqual(access, want) {
		t.Fatalf("access after bad restore = %+v, want %+v", access, want)
	}
}
