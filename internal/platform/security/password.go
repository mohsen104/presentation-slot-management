// Package security provides low-level cryptographic helpers (password
// hashing, JWT signing, opaque tokens) shared by any feature that needs to
// store or verify credentials or issue tokens.
package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id hashing parameters, following the OWASP Password Storage Cheat
// Sheet recommendation (m=19 MiB, t=2, p=1). Changing any of these values
// makes NeedsRehash report true for hashes produced with older parameters,
// so existing hashes are transparently upgraded on successful login.
const (
	argon2MemoryKiB = 19 * 1024
	argon2Time      = 2
	argon2Threads   = 1
	argon2KeyLen    = 32
	argon2SaltLen   = 16
	argon2Algorithm = "argon2id"
)

// HashPassword hashes a plaintext password using Argon2id with a random
// salt and returns it in the standard PHC string format
// ($argon2id$v=19$m=...,t=...,p=...$salt$hash).
func HashPassword(password string) (string, error) {
	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("security: failed to generate salt: %w", err)
	}

	key := argon2.IDKey(
		[]byte(password),
		salt,
		argon2Time,
		argon2MemoryKiB,
		argon2Threads,
		argon2KeyLen,
	)

	return encodePHC(salt, key), nil
}

// ComparePassword reports whether the plaintext password matches the given
// PHC-encoded Argon2id hash, using the parameters and salt stored in the
// hash itself. It returns an error if they do not match or if the hash is
// malformed.
func ComparePassword(hash, password string) error {
	params, err := parsePHC(hash)
	if err != nil {
		return fmt.Errorf("security: failed to parse password hash: %w", err)
	}

	key := argon2.IDKey(
		[]byte(password),
		params.salt,
		params.time,
		params.memory,
		params.threads,
		uint32(len(params.key)),
	)

	if subtle.ConstantTimeCompare(key, params.key) != 1 {
		return errors.New("security: password does not match hash")
	}

	return nil
}

// NeedsRehash reports whether the given hash was produced with parameters
// different from the current ones, meaning the password should be re-hashed
// (after a successful verification) to keep hashes up to date.
func NeedsRehash(hash string) bool {
	params, err := parsePHC(hash)
	if err != nil {
		return false
	}

	return params.memory != argon2MemoryKiB ||
		params.time != argon2Time ||
		params.threads != argon2Threads
}

// argon2Params holds the decoded parameters and material of a PHC hash.
type argon2Params struct {
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	key     []byte
}

// encodePHC renders salt and derived key as a PHC-formatted string.
func encodePHC(salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf(
		"$%s$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2Algorithm,
		argon2.Version,
		argon2MemoryKiB,
		argon2Time,
		argon2Threads,
		b64.EncodeToString(salt),
		b64.EncodeToString(key),
	)
}

// parsePHC decodes a PHC-formatted Argon2id hash into its parameters.
func parsePHC(hash string) (*argon2Params, error) {
	parts := strings.Split(hash, "$")
	// Format: "", algorithm, version, parameters, salt, hash.
	if len(parts) != 6 || parts[0] != "" {
		return nil, errors.New("security: malformed password hash")
	}

	if parts[1] != argon2Algorithm {
		return nil, fmt.Errorf("security: unsupported hash algorithm %q", parts[1])
	}

	if !strings.HasPrefix(parts[2], "v=") {
		return nil, errors.New("security: missing hash version")
	}
	if version, err := strconv.Atoi(strings.TrimPrefix(parts[2], "v=")); err != nil || version != argon2.Version {
		return nil, errors.New("security: invalid hash version")
	}

	var params argon2Params
	for _, field := range strings.Split(parts[3], ",") {
		name, value, found := strings.Cut(field, "=")
		if !found {
			return nil, fmt.Errorf("security: invalid hash parameter %q", field)
		}

		switch name {
		case "m":
			memory, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("security: invalid memory parameter: %w", err)
			}
			params.memory = uint32(memory)
		case "t":
			time, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("security: invalid time parameter: %w", err)
			}
			params.time = uint32(time)
		case "p":
			threads, err := strconv.ParseUint(value, 10, 8)
			if err != nil {
				return nil, fmt.Errorf("security: invalid threads parameter: %w", err)
			}
			params.threads = uint8(threads)
		default:
			return nil, fmt.Errorf("security: unknown hash parameter %q", name)
		}
	}

	var err error
	if params.salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil {
		return nil, fmt.Errorf("security: invalid hash salt: %w", err)
	}
	if params.key, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil {
		return nil, fmt.Errorf("security: invalid hash key: %w", err)
	}

	if params.memory == 0 || params.time == 0 || params.threads == 0 ||
		len(params.salt) < 8 || len(params.salt) > 64 || len(params.key) < 16 || len(params.key) > 64 ||
		params.memory < 8*uint32(params.threads) || params.memory > 256*1024 || params.time > 10 || params.threads > 16 {
		return nil, errors.New("security: incomplete password hash parameters")
	}

	return &params, nil
}
