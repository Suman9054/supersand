package comands

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	model "github.com/suman9054/supersand/model"

	"github.com/suman9054/supersand/store"
)

/* i have to creat init,status,config,pull,run,stop and delete commnad. */

// supersand command's

const (
	pwSaltLen = 16
	pwKeyLen  = 32
	pwIter    = 100_000
)

type comands struct {
	s          store.Storeapi
	configpath string
	logpath    string
	usernames  map[string][16]byte
}

type user struct {
	id       [16]byte
	username string
	password string
}

func newcomands(s store.Storeapi) *comands {
	return &comands{s: s, usernames: make(map[string][16]byte)}
}

func hashPassword(password string) ([]byte, error) {
	salt := make([]byte, pwSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pwIter, pwKeyLen)
	if err != nil {
		return nil, err
	}
	return append(salt, dk...), nil
}

func verifyPassword(stored []byte, password string) bool {
	if len(stored) != pwSaltLen+pwKeyLen {
		return false
	}
	salt := stored[:pwSaltLen]
	want := stored[pwSaltLen:]
	got, err := pbkdf2.Key(sha256.New, password, salt, pwIter, pwKeyLen)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// user related comands

func (c *comands) CreatNewuser(u user) error {
	if u.id == ([16]byte{}) {
		u.id = [16]byte(uuid.New())
	}
	pwHash, err := hashPassword(u.password)
	if err != nil {
		return err
	}
	if err := c.s.CreatUser(&store.UserObject{Id: u.id[:], Username: []byte(u.username), Password: pwHash}); err != nil {
		return err
	}
	if c.usernames == nil {
		c.usernames = make(map[string][16]byte)
	}
	c.usernames[u.username] = u.id
	return nil
}

func (c *comands) Loginuser(u user) error {
	id := u.id
	if id == ([16]byte{}) {
		found, ok := c.usernames[u.username]
		if !ok {
			return fmt.Errorf("wrong password or username")
		}
		id = found
	}
	err, userd := c.s.GetuserData(id)
	if err != nil {
		return err
	}

	if string(userd.Username) != u.username || !verifyPassword(userd.Password, u.password) {
		return fmt.Errorf("wrong password or username")
	}

	userd.Active = true
	if err := c.s.UpdateuserData(userd); err != nil {
		return err
	}
	return nil
}

func (c *comands) Deleteuser(id [16]byte) error {
	if err := c.s.DeleteUser(id); err != nil {
		return err
	}
	return nil
}

// session related commands
type session struct {
	id      [16]byte
	users   user
	sespath string
}

func (c *comands) CreatNewsession(se session) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home dir: %w", err)
	}
	if se.id == ([16]byte{}) {
		se.id = [16]byte(uuid.New())
	}
	rootpath := filepath.Join(home, ".config", "supersand", "db", "sessiondb", se.sespath)
	if err := os.MkdirAll(rootpath, 0755); err != nil {
		return err
	}

	// todo i have to write the config file baesd of template
	if err := c.s.CreatNewSession(&store.Sessionobject{Id: se.id[:], UserId: se.users.id[:], Configdir: rootpath}); err != nil {
		os.RemoveAll(rootpath)
		return err
	}
	c.configpath = rootpath
	return nil
}

func (c *comands) Deletsession(id [16]byte) error {
	if err := c.s.DeleteSession(id); err != nil {
		return err
	}
	// todo i have to also delet the secrets of this session
	return nil
}

func (c *comands) GetsessionData(id [16]byte) (error, *store.Sessionobject) {
	var def *store.Sessionobject

	err, data := c.s.GetsessionData(id)
	if err != nil {
		return err, def
	}

	return nil, data
}

// secrets comands

type secrect struct {
	id        [16]byte
	key       string
	val       string
	userid    [16]byte
	golbal    bool
	sessionid [16]byte
}

func (c *comands) CreatNewSecret(sec secrect) error {
	// todo i have to encode secret fields
	// still his is present i dont know when i am going to do this work
	/*
	   space for the work so that i can remember
	*/
	// i am just an ediot i dont know what is was writing
	if sec.id == ([16]byte{}) {
		sec.id = [16]byte(uuid.New())
	}
	if sec.golbal {
		return c.s.CreatNewSecret(&store.SecrecObject{Id: sec.id[:], Key: []byte(sec.key), Value: []byte(sec.val), Userid: sec.userid[:], Scope: &model.Secret_Global{}})
	}
	return c.s.CreatNewSecret(&store.SecrecObject{Id: sec.id[:], Key: []byte(sec.key), Value: []byte(sec.val), Userid: sec.userid[:], Scope: &model.Secret_SessionId{SessionId: sec.sessionid[:]}})
}

func (c *comands) DeletSecret(id [16]byte) error {
	if err := c.s.DeleteSecret(id); err != nil {
		return err
	}

	return nil
}

func (c *comands) GetLogs(id [16]byte) ([]byte, error) {
	// i thing ai helps me to write good quality code in small amout of time it just cach an small bug and fixed it. tha i have just ignored i dont know why it hing no neeed of any stupit error handling
	if c.logpath == "" {
		return nil, fmt.Errorf("log path is not configured for session %x", id)
	}
	data, err := os.ReadFile(c.logpath)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (c *comands) Getlogsstream(id [16]byte) {

}

func (c *comands) WriteLinuxCommands(id [16]byte) {}
