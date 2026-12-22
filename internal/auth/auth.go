package auth

import (
	"fmt"

	"github.com/suman9054/supersand/healper"
)

/* this packge provide session acess token and refrase tokean andlos provide publik key to autorize
clients at tim of handsake */

// HashPassword hashes a plaintext password using a random salt.
func HashPassword(password string) ([]byte, error) {
	return healper.MakeHashWithSalt(password)
}

// VerifyLogin checks the provided username and password against stored credentials.
func VerifyLogin(username string, storedUsername, storedHash []byte, password string) error {
	if string(storedUsername) != username || !healper.VerifyHash(storedHash, password) {
		return fmt.Errorf("wrong password or username")
	}
	return nil
}
