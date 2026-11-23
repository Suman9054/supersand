package store

import (
	"testing"

	model "github.com/suman9054/supersand/model"
)

// keyOf derives the [16]byte storage key the same way store.CreatUser and
// store.UpdateuserData do: the first 16 bytes of the user Id.
func keyOf(id []byte) [16]byte {
	var k [16]byte
	copy(k[:], id)
	return k
}

// newTestStore builds a *store backed by a WAL in a temp dir. This keeps the
// tests hermetic: it avoids Initwal(), which would otherwise write to the real
// ~/.config path. The store APIs under test behave identically.
func newTestStore(t *testing.T) (*store, *WAL) {
	t.Helper()
	dir := t.TempDir()
	w, err := openwal(Options{Dir: dir, SegmentMaxBytes: 1 << 20, SyncOnWrite: true})
	if err != nil {
		t.Fatal(err)
	}
	return &store{Chash: newChach(1024), Wal: w}, w
}

func TestStoreCreatUserPersists(t *testing.T) {
	s, _ := newTestStore(t)
	id := []byte("user-one-12345")
	if err := s.CreatUser(&UserObject{Id: id}); err != nil {
		t.Fatal(err)
	}
	err, got := s.GetuserData(keyOf(id))
	if err != nil {
		t.Fatalf("GetuserData after create: %v", err)
	}
	if got == nil || string(got.Id) != string(id) {
		t.Fatalf("unexpected user: %+v", got)
	}
}

func TestStoreUpdateuserData(t *testing.T) {
	s, _ := newTestStore(t)
	id := []byte("user-update-123")
	if err := s.CreatUser(&UserObject{Id: id}); err != nil {
		t.Fatal(err)
	}

	updated := &UserObject{Id: id, Username: []byte("bob-updated")}
	if err := s.UpdateuserData(updated); err != nil {
		t.Fatal(err)
	}

	err, got := s.GetuserData(keyOf(id))
	if err != nil {
		t.Fatalf("GetuserData after update: %v", err)
	}
	if string(got.Username) != "bob-updated" {
		t.Fatalf("update not reflected: %q", got.Username)
	}
}

func TestStoreDeleteUser(t *testing.T) {
	s, _ := newTestStore(t)
	id := []byte("user-del-12345")
	k := keyOf(id)
	if err := s.CreatUser(&UserObject{Id: id}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(k); err != nil {
		t.Fatal(err)
	}
	// The key is gone from the cache and tombstoned in the WAL, so a read must
	// fail rather than return the previously created user.
	if err, _ := s.GetuserData(k); err == nil {
		t.Fatal("expected error after DeleteUser")
	}
}

func TestStoreGetMissingUser(t *testing.T) {
	s, _ := newTestStore(t)
	if err, _ := s.GetuserData(keyOf([]byte("nope-missing-12"))); err == nil {
		t.Fatal("expected error for a user that was never created")
	}
}

func TestStorePersistenceAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	w1, err := openwal(Options{Dir: dir, SegmentMaxBytes: 1 << 20, SyncOnWrite: true})
	if err != nil {
		t.Fatal(err)
	}
	s1 := &store{Chash: newChach(1024), Wal: w1}
	id := []byte("user-persist-12")
	k := keyOf(id)
	if err := s1.CreatUser(&UserObject{Id: id}); err != nil {
		t.Fatal(err)
	}
	// Flush + close so the segment is on disk for the next open.
	if err := w1.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen the same directory: a fresh store with an empty cache must still
	// read the user back from the WAL (exercising the bloom-recovery path).
	w2, err := openwal(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()
	s2 := &store{Chash: newChach(1024), Wal: w2}

	err, got := s2.GetuserData(k)
	if err != nil {
		t.Fatalf("GetuserData after reopen: %v", err)
	}
	if got == nil || string(got.Id) != string(id) {
		t.Fatalf("persisted user mismatch: %+v", got)
	}
}

func TestStoreCacheSetGetRemove(t *testing.T) {
	s := &store{Chash: newChach(1024)}
	var k [16]byte
	copy(k[:], "user-key")
	s.Chash.Set(k, &UserObject{Id: []byte("user-key")})
	v, ok := s.Chash.Get(k)
	if !ok {
		t.Fatal("expected cached value")
	}
	uo, ok := v.(*UserObject)
	if !ok {
		t.Fatalf("expected *UserObject, got %T", v)
	}
	if uo == nil || string(uo.Id) != "user-key" {
		t.Fatalf("unexpected cached value: %+v", v)
	}
	if !s.Chash.Remove(k) {
		t.Fatal("expected remove to succeed")
	}
	_, ok = s.Chash.Get(k)
	if ok {
		t.Fatal("expected value gone after remove")
	}
}

// kvKey16 converts a short string into a [16]byte store key.
func kvKey16(s string) [16]byte {
	var k [16]byte
	copy(k[:], s)
	return k
}

func TestKVUserCreateAndGet(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-user-1")
	key := kvKey16("kv-user-1")

	u := &UserObject{
		Id:       id,
		Username: []byte("alice"),
		Password: []byte("pw"),
		Active:   true,
	}
	if err := s.CreatUser(u); err != nil {
		t.Fatalf("CreatUser: %v", err)
	}

	err, got := s.GetuserData(key)
	if err != nil {
		t.Fatalf("GetuserData: %v", err)
	}
	if got == nil {
		t.Fatal("expected user, got nil")
	}
	if string(got.Username) != "alice" {
		t.Fatalf("username mismatch: got %q", got.Username)
	}
	if string(got.Id) != string(id) {
		t.Fatalf("id mismatch: got %q", got.Id)
	}
}

func TestKVUserUpdate(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-user-update")
	key := kvKey16("kv-user-update")

	u := &UserObject{
		Id:       id,
		Username: []byte("bob"),
		Password: []byte("pw"),
	}
	if err := s.CreatUser(u); err != nil {
		t.Fatalf("CreatUser: %v", err)
	}

	err, got := s.GetuserData(key)
	if err != nil {
		t.Fatalf("GetuserData: %v", err)
	}
	got.Username = []byte("bob-updated")
	if err := s.UpdateuserData(got); err != nil {
		t.Fatalf("UpdateuserData: %v", err)
	}

	err, got2 := s.GetuserData(key)
	if err != nil {
		t.Fatalf("GetuserData after update: %v", err)
	}
	if string(got2.Username) != "bob-updated" {
		t.Fatalf("update not reflected: got %q", got2.Username)
	}
}

func TestKVUserDelete(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-user-del")
	key := kvKey16("kv-user-del")

	u := &UserObject{
		Id:       id,
		Username: []byte("carol"),
		Password: []byte("pw"),
	}
	if err := s.CreatUser(u); err != nil {
		t.Fatalf("CreatUser: %v", err)
	}

	if err := s.DeleteUser(key); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	if err, _ := s.GetuserData(key); err == nil {
		t.Fatal("expected error after DeleteUser")
	}
}

func TestKVGetMissingUser(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	if err, _ := s.GetuserData(kvKey16("no-such-user")); err == nil {
		t.Fatal("expected error for missing user")
	}
}

func TestKVSessionCreateAndGet(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-session-1")
	userID := []byte("kv-user-1")
	key := kvKey16("kv-session-1")

	sess := &Sessionobject{
		Id:        id,
		UserId:    userID,
		Configdir: "/tmp/supersand/session/1",
	}
	if err := s.CreatNewSession(sess); err != nil {
		t.Fatalf("CreatNewSession: %v", err)
	}

	err, got := s.GetsessionData(key)
	if err != nil {
		t.Fatalf("GetsessionData: %v", err)
	}
	if got == nil {
		t.Fatal("expected session, got nil")
	}
	if string(got.UserId) != string(userID) {
		t.Fatalf("userid mismatch: got %q", got.UserId)
	}
}

func TestKVSessionDelete(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-session-del")
	key := kvKey16("kv-session-del")

	sess := &Sessionobject{
		Id:        id,
		UserId:    []byte("u"),
		Configdir: "/tmp/x",
	}
	if err := s.CreatNewSession(sess); err != nil {
		t.Fatalf("CreatNewSession: %v", err)
	}

	if err := s.DeleteSession(key); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}

	if err, _ := s.GetsessionData(key); err == nil {
		t.Fatal("expected error after DeleteSession")
	}
}

func TestKVSecretCreateAndGet(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-secret-1")
	userID := []byte("kv-user-1")
	key := kvKey16("kv-secret-1")

	sec := &SecrecObject{
		Id:     id,
		Key:    []byte("token"),
		Value:  []byte("supersecret"),
		Userid: userID,
		Scope:  &model.Secret_Global{},
	}
	if err := s.CreatNewSecret(sec); err != nil {
		t.Fatalf("CreatNewSecret: %v", err)
	}

	err, got := s.GetsecretData(key)
	if err != nil {
		t.Fatalf("GetsecretData: %v", err)
	}
	if got == nil {
		t.Fatal("expected secret, got nil")
	}
	if string(got.Value) != "supersecret" {
		t.Fatalf("value mismatch: got %q", got.Value)
	}
}

func TestKVSecretDelete(t *testing.T) {
	s, w := newTestStore(t)
	defer w.Close()

	id := []byte("kv-secret-del")
	key := kvKey16("kv-secret-del")

	sec := &SecrecObject{
		Id:     id,
		Key:    []byte("k"),
		Value:  []byte("v"),
		Userid: []byte("u"),
		Scope:  &model.Secret_Global{},
	}
	if err := s.CreatNewSecret(sec); err != nil {
		t.Fatalf("CreatNewSecret: %v", err)
	}

	if err := s.DeleteSecret(key); err != nil {
		t.Fatalf("DeleteSecret: %v", err)
	}

	if err, _ := s.GetsecretData(key); err == nil {
		t.Fatal("expected error after DeleteSecret")
	}
}

func TestKVPersistenceAcrossReopen(t *testing.T) {
	dir := t.TempDir()

	w1, err := openwal(Options{Dir: dir, SegmentMaxBytes: 1 << 20, SyncOnWrite: true})
	if err != nil {
		t.Fatal(err)
	}
	s1 := &store{Chash: newChach(1024), Wal: w1}

	id := []byte("kv-persist-user")
	key := kvKey16("kv-persist-user")

	u := &UserObject{
		Id:       id,
		Username: []byte("persist"),
		Password: []byte("pw"),
	}
	if err := s1.CreatUser(u); err != nil {
		t.Fatalf("CreatUser: %v", err)
	}

	if err := w1.Close(); err != nil {
		t.Fatal(err)
	}

	w2, err := openwal(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()

	s2 := &store{Chash: newChach(1024), Wal: w2}
	err, got := s2.GetuserData(key)
	if err != nil {
		t.Fatalf("GetuserData after reopen: %v", err)
	}
	if got == nil || string(got.Username) != "persist" {
		t.Fatalf("persisted user mismatch: %+v", got)
	}
}

func TestKVCacheSetGetRemove(t *testing.T) {
	s := &store{Chash: newChach(16)}
	key := kvKey16("cache-user")

	s.Chash.Set(key, &UserObject{Id: []byte("cache-user")})

	v, ok := s.Chash.Get(key)
	if !ok {
		t.Fatal("expected cached value")
	}
	uo, ok := v.(*UserObject)
	if !ok {
		t.Fatalf("expected *UserObject, got %T", v)
	}
	if uo == nil || string(uo.Id) != "cache-user" {
		t.Fatalf("unexpected cached value: %+v", v)
	}

	if !s.Chash.Remove(key) {
		t.Fatal("expected remove to succeed")
	}
	if _, ok := s.Chash.Get(key); ok {
		t.Fatal("expected value gone after remove")
	}
}
