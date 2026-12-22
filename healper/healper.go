// Package healper provide an function to genrate unique uuids for users and containers
package healper

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

const (
	hashSaltLen = 16
	hashKeyLen  = 32
	hashIter    = 100_000
)

type Status int

const FOlderpath = "~/.config/supersand"

const (
	Active Status = iota
	Stopped
	Pending
)

func PrintBanner() {
	fmt.Println(`
   ███████╗██╗   ██╗██████╗ ███████╗██████╗ ███████╗ █████╗ ███╗   ██╗██████╗ 
   ██╔════╝██║   ██║██╔══██╗██╔════╝██╔══██╗██╔════╝██╔══██╗████╗  ██║██╔══██╗
   ███████╗██║   ██║██████╔╝█████╗  ██████╔╝███████╗███████║██╔██╗ ██║██║  ██║
   ╚════██║██║   ██║██╔═══╝ ██╔══╝  ██╔══██╗╚════██║██╔══██║██║╚██╗██║██║  ██║
   ███████║╚██████╔╝██║     ███████╗██║  ██║███████║██║  ██║██║ ╚████║██████╔╝
   ╚══════╝ ╚═════╝ ╚═╝     ╚══════╝╚═╝  ╚═╝╚══════╝╚═╝  ╚═╝╚═╝  ╚═══╝╚═════╝ 

  ⚡  Supersand — Secure Sandbox Runtime  ⚡`) // it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
}

func GetTotalRAM() int {
	// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	lines := strings.Split(string(data), "\n")

	for _, line := range lines {
		if strings.HasPrefix(line, "MemTotal") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return 0
			}
			kb, err := strconv.Atoi(fields[1])
			if err != nil {
				return 0
			}
			return kb / 1024
		}
	}
	return 0
}

func DecideLimits() int {
	totalRAM := GetTotalRAM()
	cpuCores := runtime.NumCPU()

	// Reserve 30% for system
	usableRAM := int(float64(totalRAM) * 0.7)

	// Decide per container usage
	memPerContainer := 256 // MB (tunable)

	maxByRAM := usableRAM / memPerContainer

	// CPU logic (0.5 core per container)
	cpuPerContainer := 0.5
	maxByCPU := int(float64(cpuCores) / cpuPerContainer)

	// Final limit = min of both
	maxContainers := min(maxByRAM, maxByCPU)
	// it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
	if maxContainers < 1 {
		return 1
	}
	return maxContainers
}

// MakeHashWithSalt derives a salted PBKDF2-SHA256 hash of secretcode and returns salt || hash.
func MakeHashWithSalt(secretcode string) ([]byte, error) {
	salt := make([]byte, hashSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	dk, err := pbkdf2.Key(sha256.New, secretcode, salt, hashIter, hashKeyLen)
	if err != nil {
		return nil, err
	}
	return append(salt, dk...), nil
}

// VerifyHash checks secretcode against a stored salt || hash produced by MakeHashWithSalt.
func VerifyHash(stored []byte, secretcode string) bool {
	if len(stored) != hashSaltLen+hashKeyLen {
		return false
	}
	salt := stored[:hashSaltLen]
	want := stored[hashSaltLen:]
	got, err := pbkdf2.Key(sha256.New, secretcode, salt, hashIter, hashKeyLen)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
