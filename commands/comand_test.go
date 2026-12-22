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
