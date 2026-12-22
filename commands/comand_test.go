package comands

import (
	"testing"

	"github.com/suman9054/supersand/store"
)

func TestCreatuser(t *testing.T) {
	// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
	s, err := store.NewstoreWithDir(t.TempDir())
	if err != nil {
		t.Fatalf("NewstoreWithDir: %v", err)
	}
	c := newcomands(s)
	if err := c.CreatNewuser(user{username: "suman", password: "hazra123"}); err != nil {
		t.Fatalf("creatuser: %v", err)
	}
}

func TestLoginuser(t *testing.T) {
	s, err := store.NewstoreWithDir(t.TempDir())
	if err != nil {
		t.Fatalf("NewstoreWithDir: %v", err)
	}
	c := newcomands(s)
	id := [16]byte{1, 2, 3, 4}
	if err := c.CreatNewuser(user{id: id, username: "suman", password: "hazra123"}); err != nil {
		t.Fatalf("CreatNewuser: %v", err)
	}
	if err := c.Loginuser(user{id: id, username: "suman", password: "hazra123"}); err != nil {
		t.Fatalf("Loginuser valid credentials failed: %v", err)
	}
	if err := c.Loginuser(user{id: id, username: "suman", password: "wrong"}); err == nil {
		t.Fatal("expected Loginuser to fail with wrong password")
	}
	if err := c.Loginuser(user{id: id, username: "other", password: "hazra123"}); err == nil {
		t.Fatal("expected Loginuser to fail with wrong username")
	}
	if err := c.Loginuser(user{id: [16]byte{9, 9, 9}, username: "suman", password: "hazra123"}); err == nil {
		t.Fatal("expected Loginuser to fail with unknown id")
	}
}
