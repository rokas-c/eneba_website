package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const encryptedKeyPrefix = "enc:v1:"

const legacyOfferKeyMigrationVersion = 1

type keyCipher struct {
	aead cipher.AEAD
}

func newKeyCipher(encodedKey string) (*keyCipher, error) {
	if strings.TrimSpace(encodedKey) == "" {
		return nil, errors.New("KEY_ENCRYPTION_KEY is required")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encodedKey))
	if err != nil || len(key) != 32 {
		return nil, errors.New("KEY_ENCRYPTION_KEY must be base64 for exactly 32 random bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create key cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create key cipher: %w", err)
	}
	return &keyCipher{aead: aead}, nil
}

func (c *keyCipher) encrypt(plaintext string) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("key encryption is unavailable")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("create key nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), []byte("eneba-marketplace:key:v1"))
	return encryptedKeyPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (c *keyCipher) decrypt(stored string, encrypted bool) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("key encryption is unavailable")
	}
	if !encrypted || !strings.HasPrefix(stored, encryptedKeyPrefix) {
		return "", errors.New("stored key is not encrypted")
	}
	sealed, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, encryptedKeyPrefix))
	if err != nil || len(sealed) < c.aead.NonceSize()+c.aead.Overhead() {
		return "", errors.New("stored key ciphertext is invalid")
	}
	nonce, ciphertext := sealed[:c.aead.NonceSize()], sealed[c.aead.NonceSize():]
	plaintext, err := c.aead.Open(nil, nonce, ciphertext, []byte("eneba-marketplace:key:v1"))
	if err != nil {
		return "", errors.New("stored key could not be decrypted")
	}
	return string(plaintext), nil
}

func migrateStoredKeys(ctx context.Context, db *sql.DB, cipher *keyCipher) error {
	if cipher == nil || cipher.aead == nil {
		return errors.New("key encryption is unavailable")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := encryptLegacyKeyRows(ctx, tx, `SELECT id,key_code FROM offer_inventory WHERE key_encrypted=FALSE FOR UPDATE`, `UPDATE offer_inventory SET key_code=$1,key_encrypted=TRUE WHERE id=$2`, cipher); err != nil {
		return fmt.Errorf("encrypt seller inventory keys: %w", err)
	}
	if err := encryptLegacyKeyRows(ctx, tx, `SELECT id,demo_key FROM order_items WHERE key_encrypted=FALSE FOR UPDATE`, `UPDATE order_items SET demo_key=$1,key_encrypted=TRUE WHERE id=$2`, cipher); err != nil {
		return fmt.Errorf("encrypt purchased keys: %w", err)
	}
	if err := verifyEncryptedKey(ctx, tx, `SELECT key_code FROM offer_inventory WHERE key_encrypted=TRUE LIMIT 1`, cipher); err != nil {
		return fmt.Errorf("verify seller inventory encryption key: %w", err)
	}
	if err := verifyEncryptedKey(ctx, tx, `SELECT demo_key FROM order_items WHERE key_encrypted=TRUE LIMIT 1`, cipher); err != nil {
		return fmt.Errorf("verify purchased key encryption key: %w", err)
	}
	return tx.Commit()
}

func migrateLegacyOfferKeys(ctx context.Context, db *sql.DB, cipher *keyCipher) error {
	if cipher == nil || cipher.aead == nil {
		return errors.New("key encryption is unavailable")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	err = tx.QueryRowContext(ctx, `INSERT INTO schema_migrations(version) VALUES($1)
		ON CONFLICT DO NOTHING RETURNING version`, legacyOfferKeyMigrationVersion).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT id,key_code FROM offers WHERE key_code <> '' ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	type legacyOfferKey struct {
		id  string
		key string
	}
	legacyKeys := make([]legacyOfferKey, 0)
	for rows.Next() {
		var item legacyOfferKey
		if err := rows.Scan(&item.id, &item.key); err != nil {
			rows.Close()
			return err
		}
		legacyKeys = append(legacyKeys, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, legacy := range legacyKeys {
		inventory, err := tx.QueryContext(ctx, `SELECT key_code,key_encrypted FROM offer_inventory WHERE offer_id=$1`, legacy.id)
		if err != nil {
			return err
		}
		alreadyImported := false
		for inventory.Next() {
			var stored string
			var encrypted bool
			if err := inventory.Scan(&stored, &encrypted); err != nil {
				inventory.Close()
				return err
			}
			current := stored
			if encrypted {
				current, err = cipher.decrypt(stored, encrypted)
				if err != nil {
					inventory.Close()
					return fmt.Errorf("verify existing inventory for offer %q: %w", legacy.id, err)
				}
			}
			if current == legacy.key {
				alreadyImported = true
			}
		}
		if err := inventory.Err(); err != nil {
			inventory.Close()
			return err
		}
		if err := inventory.Close(); err != nil {
			return err
		}
		if !alreadyImported {
			stored, err := cipher.encrypt(legacy.key)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO offer_inventory(offer_id,key_code,key_encrypted) VALUES($1,$2,TRUE)`, legacy.id, stored); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE offers SET key_code='' WHERE id=$1`, legacy.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func verifyEncryptedKey(ctx context.Context, tx *sql.Tx, query string, cipher *keyCipher) error {
	var stored string
	err := tx.QueryRowContext(ctx, query).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = cipher.decrypt(stored, true)
	return err
}

func encryptLegacyKeyRows(ctx context.Context, tx *sql.Tx, selectSQL, updateSQL string, cipher *keyCipher) error {
	rows, err := tx.QueryContext(ctx, selectSQL)
	if err != nil {
		return err
	}
	type legacyKey struct {
		id    int64
		value string
	}
	keys := make([]legacyKey, 0)
	for rows.Next() {
		var item legacyKey
		if err := rows.Scan(&item.id, &item.value); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range keys {
		value, err := cipher.encrypt(item.value)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, updateSQL, value, item.id); err != nil {
			return err
		}
	}
	return nil
}
