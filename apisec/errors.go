package apisec

import "errors"

var (
	ErrStoreRequired          = errors.New("apisec: store is required")
	ErrRequestRequired        = errors.New("apisec: request is required")
	ErrSecretRequired         = errors.New("apisec: user secret is required")
	ErrInvalidUID             = errors.New("apisec: uid must be >= 0")
	ErrPublicUIDIssueNotAllow = errors.New("apisec: uid=0 is reserved for public api")

	ErrTimestampRequired = errors.New("apisec: timestamp is required")
	ErrTimestampExpired  = errors.New("apisec: timestamp expired")
	ErrNonceRequired     = errors.New("apisec: nonce is required")
	ErrSignRequired      = errors.New("apisec: sign is required")
	ErrInvalidMode       = errors.New("apisec: invalid mode")

	ErrCiphertextRequired = errors.New("apisec: ciphertext is required in encrypt mode")
	ErrInvalidCiphertext  = errors.New("apisec: invalid ciphertext")
	ErrInvalidSign        = errors.New("apisec: invalid sign")
	ErrDuplicateRequest   = errors.New("apisec: duplicate request")

	ErrSecretNotFound = errors.New("apisec: user secret not found")
	ErrSecretExpired  = errors.New("apisec: user secret expired")
)
