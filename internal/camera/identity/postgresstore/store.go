// Package postgresstore persists BFF sessions in PostgreSQL. Opaque browser
// session IDs are SHA-256 digests; CSRF and OIDC logout material are encrypted.
package postgresstore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"isp_management_abstraction/internal/camera/identity"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
	aead cipher.AEAD
}

func New(pool *pgxpool.Pool, encryptionKey []byte) (*Store, error) {
	if pool == nil || len(encryptionKey) != 32 {
		return nil, errors.New("BFF session PostgreSQL pool and 32-byte encryption key are required")
	}
	block, err := aes.NewCipher(encryptionKey)
	if err != nil {
		return nil, errors.New("configure BFF session encryption failed")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("configure BFF session encryption failed")
	}
	return &Store{pool: pool, aead: aead}, nil
}

func (s *Store) Create(ctx context.Context, id string, session identity.Session) error {
	if id == "" || session.Principal.ID == "" || session.Principal.Tenant == "" || session.CSRF == "" || session.IDToken == "" || session.Created.IsZero() || session.LastSeen.IsZero() {
		return errors.New("complete BFF session fields are required")
	}
	csrf, err := s.seal([]byte(session.CSRF))
	if err != nil {
		return err
	}
	idToken, err := s.seal([]byte(session.IDToken))
	if err != nil {
		return err
	}
	cameraIDs, err := json.Marshal(session.Principal.CameraIDs)
	if err != nil {
		return errors.New("encode BFF session camera assignments failed")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errors.New("persist BFF session failed")
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM camera_bff_sessions WHERE absolute_expires_at <= $1 OR last_seen_at <= $1 - ($2 * interval '1 second')`, session.Created.UTC(), identity.SessionIdleLifetime.Seconds()); err != nil {
		return errors.New("clean expired BFF sessions failed")
	}
	_, err = tx.Exec(ctx, `INSERT INTO camera_bff_sessions
		(session_id_hash,principal_id,tenant_id,subject,camera_ids,csrf_ciphertext,id_token_ciphertext,created_at,last_seen_at,absolute_expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, sessionHash(id), session.Principal.ID, session.Principal.Tenant, session.Principal.Subject,
		cameraIDs, csrf, idToken, session.Created.UTC(), session.LastSeen.UTC(), session.Created.Add(identity.SessionAbsoluteLifetime).UTC())
	if err != nil {
		return errors.New("persist BFF session failed")
	}
	if err := tx.Commit(ctx); err != nil {
		return errors.New("persist BFF session failed")
	}
	return nil
}

func (s *Store) Get(ctx context.Context, id string, now time.Time) (identity.Session, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return identity.Session{}, false, errors.New("read BFF session failed")
	}
	defer tx.Rollback(ctx)
	var principalID, tenantID, subject string
	var cameraIDsRaw, csrfCiphertext, idTokenCiphertext []byte
	var created, lastSeen, absoluteExpires time.Time
	err = tx.QueryRow(ctx, `SELECT principal_id,tenant_id,subject,camera_ids,csrf_ciphertext,id_token_ciphertext,created_at,last_seen_at,absolute_expires_at
		FROM camera_bff_sessions WHERE session_id_hash=$1 FOR UPDATE`, sessionHash(id)).Scan(&principalID, &tenantID, &subject, &cameraIDsRaw, &csrfCiphertext, &idTokenCiphertext, &created, &lastSeen, &absoluteExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.Session{}, false, nil
	}
	if err != nil {
		return identity.Session{}, false, errors.New("read BFF session failed")
	}
	if !now.Before(absoluteExpires) || !now.Before(lastSeen.Add(identity.SessionIdleLifetime)) {
		if _, err := tx.Exec(ctx, `DELETE FROM camera_bff_sessions WHERE session_id_hash=$1`, sessionHash(id)); err != nil {
			return identity.Session{}, false, errors.New("expire BFF session failed")
		}
		if err := tx.Commit(ctx); err != nil {
			return identity.Session{}, false, errors.New("expire BFF session failed")
		}
		return identity.Session{}, false, nil
	}
	csrf, err := s.open(csrfCiphertext)
	if err != nil {
		return identity.Session{}, false, errors.New("BFF session protected data is unavailable")
	}
	idToken, err := s.open(idTokenCiphertext)
	if err != nil {
		return identity.Session{}, false, errors.New("BFF session protected data is unavailable")
	}
	var cameraIDs []string
	if err := json.Unmarshal(cameraIDsRaw, &cameraIDs); err != nil {
		return identity.Session{}, false, errors.New("BFF session camera assignments are invalid")
	}
	if _, err := tx.Exec(ctx, `UPDATE camera_bff_sessions SET last_seen_at=$2 WHERE session_id_hash=$1`, sessionHash(id), now.UTC()); err != nil {
		return identity.Session{}, false, errors.New("refresh BFF session activity failed")
	}
	if err := tx.Commit(ctx); err != nil {
		return identity.Session{}, false, errors.New("refresh BFF session activity failed")
	}
	return identity.Session{Principal: identity.Principal{ID: principalID, Tenant: tenantID, Subject: subject, CameraIDs: cameraIDs}, CSRF: string(csrf), IDToken: string(idToken), Created: created, LastSeen: now.UTC()}, true, nil
}

// IsActive checks whether a BFF session exists and has not reached its idle or
// absolute expiration without mutating last_seen_at or taking a row lock.
func (s *Store) IsActive(ctx context.Context, id string, now time.Time) (bool, error) {
	var lastSeen, absoluteExpires time.Time
	err := s.pool.QueryRow(ctx, `SELECT last_seen_at, absolute_expires_at FROM camera_bff_sessions WHERE session_id_hash=$1`, sessionHash(id)).Scan(&lastSeen, &absoluteExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, errors.New("read BFF session failed")
	}
	return now.Before(absoluteExpires) && now.Before(lastSeen.Add(identity.SessionIdleLifetime)), nil
}

func (s *Store) Delete(ctx context.Context, id string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM camera_bff_sessions WHERE session_id_hash=$1`, sessionHash(id)); err != nil {
		return errors.New("delete BFF session failed")
	}
	return nil
}

func (s *Store) seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, errors.New("encrypt BFF session data failed")
	}
	return s.aead.Seal(nonce, nonce, plaintext, []byte("nexsutra-camera-bff-session-v1")), nil
}

func (s *Store) open(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) < s.aead.NonceSize()+s.aead.Overhead() {
		return nil, errors.New("encrypted BFF session data is truncated")
	}
	nonce := ciphertext[:s.aead.NonceSize()]
	plaintext, err := s.aead.Open(nil, nonce, ciphertext[s.aead.NonceSize():], []byte("nexsutra-camera-bff-session-v1"))
	if err != nil {
		return nil, fmt.Errorf("decrypt protected BFF session field: %w", err)
	}
	return plaintext, nil
}

func sessionHash(id string) []byte {
	digest := sha256.Sum256([]byte(id))
	return digest[:]
}
