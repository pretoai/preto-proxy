package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// UT-CRYPTO-1: Encrypt → Decrypt round-trip must return original plaintext
func TestCrypto_EncryptDecrypt_RoundTrip(t *testing.T) {
	crypto, err := NewCrypto("12345678901234567890123456789012")
	require.NoError(t, err)

	plaintext := "sk-test_openai_key_abc123"
	ciphertext, err := crypto.Encrypt(plaintext)
	require.NoError(t, err)

	decrypted, err := crypto.Decrypt(ciphertext)
	require.NoError(t, err)

	assert.Equal(t, plaintext, decrypted)
}

// UT-CRYPTO-2: Two encryptions of the same plaintext produce different ciphertexts (random nonce)
func TestCrypto_Encrypt_ProducesDifferentCiphertexts(t *testing.T) {
	crypto, err := NewCrypto("12345678901234567890123456789012")
	require.NoError(t, err)

	plaintext := "sk-test_openai_key_abc123"
	ct1, err := crypto.Encrypt(plaintext)
	require.NoError(t, err)
	ct2, err := crypto.Encrypt(plaintext)
	require.NoError(t, err)

	assert.NotEqual(t, ct1, ct2, "AES-GCM uses random nonce so ciphertexts should differ")
}

// UT-CRYPTO-3: Decrypting with a different key returns an error
func TestCrypto_Decrypt_WrongKey_ReturnsError(t *testing.T) {
	cryptoA, err := NewCrypto("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA1")
	require.NoError(t, err)
	cryptoB, err := NewCrypto("BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB2")
	require.NoError(t, err)

	ciphertext, err := cryptoA.Encrypt("secret")
	require.NoError(t, err)

	_, err = cryptoB.Decrypt(ciphertext)
	assert.Error(t, err)
}

// UT-CRYPTO-4: Tampered ciphertext fails authentication tag verification
func TestCrypto_Decrypt_TamperedCiphertext_ReturnsError(t *testing.T) {
	crypto, err := NewCrypto("12345678901234567890123456789012")
	require.NoError(t, err)

	ciphertext, err := crypto.Encrypt("secret")
	require.NoError(t, err)

	// Flip last byte to tamper the ciphertext
	b := []byte(ciphertext)
	b[len(b)-1] ^= 0xFF
	tampered := string(b)

	_, err = crypto.Decrypt(tampered)
	assert.Error(t, err)
}

// UT-CRYPTO-5: NewCrypto rejects keys that are not exactly 32 bytes
func TestCrypto_KeyLength_32Bytes(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		wantErr bool
	}{
		{"16-byte key (AES-128)", "1234567890123456", true},
		{"31-byte key", "1234567890123456789012345678901", true},
		{"32-byte key (valid)", "12345678901234567890123456789012", false},
		{"33-byte key", "123456789012345678901234567890123", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewCrypto(tt.key)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
