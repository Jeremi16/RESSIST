// Package secretbox encrypts the credentials stored in the database (Google
// tokens and the Moodle calendar URL, which contains an authtoken).
//
// Encryption is off until DATA_ENCRYPTION_KEY is set. Values written before
// that stay readable, so the key can be added to a running deployment.
package secretbox

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"

	"gorm.io/gorm/schema"
)

// Prefix marks an encrypted value.
const Prefix = "enc:v1:"

// ErrNoKey is returned when an encrypted value is read without a key.
var ErrNoKey = errors.New("DATA_ENCRYPTION_KEY is required to read encrypted data")

var active atomic.Pointer[cipher.AEAD]

func init() {
	schema.RegisterSerializer("secret", serializer{})
}

// Configure sets the process-wide key: 32 bytes, as 64 hex characters or
// base64. An empty key turns encryption of new values off.
func Configure(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		active.Store(nil)
		return nil
	}
	key, err := hex.DecodeString(raw)
	if err != nil {
		key, err = base64.StdEncoding.DecodeString(raw)
	}
	if err != nil || len(key) != 32 {
		return errors.New("DATA_ENCRYPTION_KEY must be 32 bytes, hex or base64 encoded (openssl rand -hex 32)")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	active.Store(&aead)
	return nil
}

// Enabled reports whether new values are encrypted.
func Enabled() bool { return active.Load() != nil }

// IsSealed reports whether a stored value is encrypted.
func IsSealed(stored string) bool { return strings.HasPrefix(stored, Prefix) }

// Seal encrypts a value for storage. GORM applies serializers to structs but
// not to map updates, so every map that writes a secret column must call it.
func Seal(plain string) (string, error) {
	aead := active.Load()
	if aead == nil || plain == "" {
		return plain, nil
	}
	nonce := make([]byte, (*aead).NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return Prefix + base64.RawStdEncoding.EncodeToString((*aead).Seal(nonce, nonce, []byte(plain), nil)), nil
}

// Open decrypts a stored value; values without the prefix are returned as is.
func Open(stored string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	aead := active.Load()
	if aead == nil {
		return "", ErrNoKey
	}
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, Prefix))
	if err != nil || len(data) < (*aead).NonceSize() {
		return "", errors.New("encrypted value is malformed")
	}
	size := (*aead).NonceSize()
	plain, err := (*aead).Open(nil, data[:size], data[size:], nil)
	if err != nil {
		return "", errors.New("encrypted value cannot be read with this DATA_ENCRYPTION_KEY")
	}
	return string(plain), nil
}

// serializer implements the "secret" GORM serializer for *string fields.
type serializer struct{}

func (serializer) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, dbValue interface{}) error {
	var value *string
	switch v := dbValue.(type) {
	case nil:
	case string:
		value = &v
	case []byte:
		s := string(v)
		value = &s
	case *string:
		value = v
	default:
		return fmt.Errorf("%s: unsupported type %T", field.Name, dbValue)
	}
	if value != nil {
		plain, err := Open(*value)
		if err != nil {
			return fmt.Errorf("%s: %w", field.Name, err)
		}
		value = &plain
	}
	field.ReflectValueOf(ctx, dst).Set(reflect.ValueOf(value))
	return nil
}

func (serializer) Value(_ context.Context, field *schema.Field, _ reflect.Value, fieldValue interface{}) (interface{}, error) {
	value, ok := fieldValue.(*string)
	if !ok {
		return nil, fmt.Errorf("%s: unsupported type %T", field.Name, fieldValue)
	}
	if value == nil {
		return nil, nil
	}
	return Seal(*value)
}
