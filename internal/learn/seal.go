package learn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"strconv"
)

// An answer is checked against AnswerMAC, which cannot be turned back. The
// sealed copy exists only so that an administrator can read the answer again.
// Its key is derived from the answer key, so neither is in the database, and
// the question is authenticated: a value moved to another row does not open.

// SealAnswer encrypts the answer of a question.
func SealAnswer(key []byte, questionID int64, answer string) ([]byte, error) {
	aead, err := answerAEAD(key)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, []byte(NormalizeAnswer(answer)), answerAAD(questionID)), nil
}

// OpenAnswer decrypts what SealAnswer made for the same question and key.
func OpenAnswer(key []byte, questionID int64, sealed []byte) (string, error) {
	aead, err := answerAEAD(key)
	if err != nil {
		return "", err
	}
	plain, err := aead.Open(nil, nil, sealed, answerAAD(questionID))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func answerAEAD(key []byte) (cipher.AEAD, error) {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("bt-answer-seal-v1"))
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func answerAAD(questionID int64) []byte {
	return []byte(strconv.FormatInt(questionID, 10))
}
