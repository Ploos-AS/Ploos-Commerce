// Package adminauth implements the local credential format shared by provisioning and the admin UI.
package adminauth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/term"
)

const prefix = "$argon2id$v=19$m=19456,t=2,p=1$"

type Credential struct {
	salt, hash []byte
}

func Parse(encoded string) (Credential, error) {
	value, ok := strings.CutPrefix(strings.TrimSpace(encoded), prefix)
	saltText, hashText, split := strings.Cut(value, "$")
	salt, saltErr := base64.RawStdEncoding.DecodeString(saltText)
	hash, hashErr := base64.RawStdEncoding.DecodeString(hashText)
	if !ok || !split || saltErr != nil || hashErr != nil || len(salt) != 16 || len(hash) != 32 {
		return Credential{}, errors.New("invalid Commerce Admin Argon2id credential file")
	}
	return Credential{salt, hash}, nil
}

func derive(password, salt []byte) []byte {
	return argon2.IDKey(password, salt, 2, 19456, 1, 32)
}

func (c Credential) Verify(password string) bool {
	if len(password) > 256 {
		return false
	}
	return subtle.ConstantTimeCompare(derive([]byte(password), c.salt), c.hash) == 1
}

func Hash(password []byte) (string, error) {
	if len(password) < 16 || len(password) > 256 {
		return "", errors.New("choose a password between 16 and 256 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	encode := base64.RawStdEncoding.EncodeToString
	return prefix + encode(salt) + "$" + encode(derive(password, salt)), nil
}

func Provision(out io.Writer) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("password provisioning requires a terminal on stdin")
	}
	read := func(prompt string) ([]byte, error) {
		_, _ = io.WriteString(os.Stderr, prompt)
		value, err := term.ReadPassword(fd)
		_, _ = io.WriteString(os.Stderr, "\n")
		return value, err
	}
	password, err := read("New Commerce Admin password: ")
	if err != nil {
		return err
	}
	defer clear(password)
	confirmation, err := read("Repeat password: ")
	if err != nil {
		return err
	}
	defer clear(confirmation)
	if subtle.ConstantTimeCompare(password, confirmation) != 1 {
		return errors.New("passwords differ")
	}
	hash, err := Hash(password)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, hash+"\n")
	return err
}
