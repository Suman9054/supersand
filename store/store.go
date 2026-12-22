package store

import (
	"errors"
	"fmt"

	model "github.com/suman9054/supersand/model"
	"google.golang.org/protobuf/proto"
)

var errWALUninitialized = errors.New("store: wal is not initialized")

type UserObject = model.UserObjet
type Sessionobject = model.Session
type SecrecObject = model.Secret

type store struct {
	Chash stable[[16]byte, any]
	Wal   Walapi
}

type Storeapi interface {
	CreatUser(user *UserObject) error
	UpdateuserData(userdata *UserObject) error
	DeleteUser(key [16]byte) error
	GetuserData(key [16]byte) (error, *UserObject)
	CreatNewSession(session *Sessionobject) error
	DeleteSession(Id [16]byte) error
	GetsessionData(id [16]byte) (error, *Sessionobject)
	CreatNewSecret(secret *SecrecObject) error
	DeleteSecret(Id [16]byte) error
	GetsecretData(id [16]byte) (error, *SecrecObject)
}

func Newstore() Storeapi {
	return &store{
		Chash: newChach(1024),
		Wal:   initwal(),
	}
}

// NewstoreWithDir creates a store rooted at dir and returns an error if the WAL cannot be opened.
// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
func NewstoreWithDir(dir string) (Storeapi, error) {
	w, err := openwal(Options{
		Dir:             dir,
		SegmentMaxBytes: defaultSegMax,
		SyncOnWrite:     true,
	})
	if err != nil {
		return nil, err
	}
	return &store{
		Chash: newChach(1024),
		Wal:   w,
	}, nil
}

// ai have fixed an write an good error
func toStoreKey(id []byte) ([16]byte, error) {
	var key [16]byte
	if len(id) == 0 || len(id) > len(key) {
		return key, fmt.Errorf("store: id length must be between 1 and 16 bytes, got %d", len(id))
	}
	copy(key[:], id)
	return key, nil
}

// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
func (s *store) walGet(id [16]byte, expected RecordType) ([]byte, error) {
	if s.Wal == nil {
		return nil, errWALUninitialized
	}
	if w, ok := s.Wal.(*WAL); ok {
		typ, payload, err := w.GetTypedRecord(id)
		if err != nil {
			return nil, err
		}
		if typ != expected {
			return nil, fmt.Errorf("store: unexpected record type %d (want %d)", typ, expected)
		}
		return payload, nil
	}
	return s.Wal.GetRecord(id)
}

func (s *store) CreatUser(user *UserObject) error {
	if s.Wal == nil {
		return errWALUninitialized
	}
	userpayload, err := proto.Marshal(user)
	if err != nil {
		return fmt.Errorf("failed to parse user data error:%w", err)
	}

	userkey, err := toStoreKey(user.Id)
	if err != nil {
		return err
	}

	// Persist to WAL before updating cache so failures never leave phantom entries.
	// it is 	an good fixed i was ediot i dont think about the entries that have been made and gote some error
	if err = s.Wal.SetRecord(TypeUserData, userpayload, userkey); err != nil {
		return fmt.Errorf("failed to creat user error:%w", err)
	}
	s.Chash.Set(userkey, user)
	return nil
}

func (s *store) UpdateuserData(userdata *UserObject) error {
	if s.Wal == nil {
		return errWALUninitialized
	}
	userpayload, err := proto.Marshal(userdata)
	if err != nil {
		return fmt.Errorf("failed to parse user data error:%w", err)
	}

	userkey, err := toStoreKey(userdata.Id)
	if err != nil {
		return err
	}

	// why ai is so obsesd with writing good error messages
	if err = s.Wal.SetRecord(TypeUserData, userpayload, userkey); err != nil {
		return fmt.Errorf("failed to update user error:%w", err)
	}
	s.Chash.Set(userkey, userdata)

	return nil
}

func (s *store) DeleteUser(id [16]byte) error {
	if s.Wal == nil {
		return errWALUninitialized
	}
	// Tombstone in WAL even if the key is evicted from cache or after restart.
	//  why i am so lazy it just complitly ignore this thanks ai
	var delpayload []byte
	if err := s.Wal.SetRecord(TypeDelete, delpayload, id); err != nil {
		return fmt.Errorf("failed to Delete User error:%w", err)
	}
	s.Chash.Remove(id)
	return nil
}

func (s *store) GetuserData(id [16]byte) (error, *UserObject) {
	var defpayload UserObject
	var user UserObject
	if payload, ok := s.Chash.Get(id); ok {
		// it is 	just an stupid error message change
		uo, ok := payload.(*UserObject)
		if !ok {
			return fmt.Errorf("store: cached value for key is %T, want *UserObject", payload), &defpayload
		}
		return nil, uo
	}
	record, err := s.walGet(id, TypeUserData)
	if err != nil {
		return err, &defpayload
	}

	if err = proto.Unmarshal(record, &user); err != nil {
		return fmt.Errorf("failed to prash record error:%w", err), &defpayload
	}
	// Populate cache on WAL read miss.
	// i mish this i shoud do it is good thanks ai
	s.Chash.Set(id, &user)
	return nil, &user
}

func (s *store) CreatNewSession(session *Sessionobject) error {
	if s.Wal == nil {
		return errWALUninitialized
	}
	sessionpayload, err := proto.Marshal(session)
	if err != nil {
		return err
	}

	sessionid, err := toStoreKey(session.Id)
	if err != nil {
		return err
	}

	if err := s.Wal.SetRecord(TypeSessionsData, sessionpayload, sessionid); err != nil {
		return err
	}
	s.Chash.Set(sessionid, session)
	return nil
}

func (s *store) DeleteSession(Id [16]byte) error {
	if s.Wal == nil {
		return errWALUninitialized
	}

	var delpayload []byte
	if err := s.Wal.SetRecord(TypeDelete, delpayload, Id); err != nil {
		return fmt.Errorf("failed to Delete Session error:%w", err)
	}
	s.Chash.Remove(Id)
	return nil
}

func (s *store) GetsessionData(id [16]byte) (error, *Sessionobject) {
	var defpayload Sessionobject
	var sess Sessionobject
	if payload, ok := s.Chash.Get(id); ok {
		// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
		so, ok := payload.(*Sessionobject)
		if !ok {
			return fmt.Errorf("store: cached value for key is %T, want *Sessionobject", payload), &defpayload
		}
		return nil, so
	}
	record, err := s.walGet(id, TypeSessionsData)
	if err != nil {
		return err, &defpayload
	}

	if err = proto.Unmarshal(record, &sess); err != nil {
		return fmt.Errorf("failed to prash record error:%w", err), &defpayload
	}

	s.Chash.Set(id, &sess)
	return nil, &sess
}

func (s *store) CreatNewSecret(secret *SecrecObject) error {
	if s.Wal == nil {
		return errWALUninitialized
	}
	secretpayload, err := proto.Marshal(secret)
	if err != nil {
		return err
	}

	secretid, err := toStoreKey(secret.Id)
	if err != nil {
		return err
	}

	if err := s.Wal.SetRecord(TypeSecretsData, secretpayload, secretid); err != nil {
		return err
	}
	s.Chash.Set(secretid, secret)
	return nil
}

func (s *store) DeleteSecret(Id [16]byte) error {
	if s.Wal == nil {
		return errWALUninitialized
	}

	var delpayload []byte
	if err := s.Wal.SetRecord(TypeDelete, delpayload, Id); err != nil {
		return fmt.Errorf("failed to Delete Secret error:%w", err)
	}
	s.Chash.Remove(Id)
	return nil
}

func (s *store) GetsecretData(id [16]byte) (error, *SecrecObject) {
	var defpayload SecrecObject
	var sec SecrecObject
	if payload, ok := s.Chash.Get(id); ok {
		// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
		so, ok := payload.(*SecrecObject)
		if !ok {
			return fmt.Errorf("store: cached value for key is %T, want *SecrecObject", payload), &defpayload
		}
		return nil, so
	}
	record, err := s.walGet(id, TypeSecretsData)
	if err != nil {
		return err, &defpayload
	}

	if err = proto.Unmarshal(record, &sec); err != nil {
		return fmt.Errorf("failed to prash record error:%w", err), &defpayload
	}
	// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
	s.Chash.Set(id, &sec)
	return nil, &sec
}
