// SPDX-License-Identifier: AGPL-3.0-only

// Two-step verification with an authenticator app (API-AUTH-TWO-FACTOR,
// US-P122.3.1): TOTP as RFC 6238 has it (SHA-1, 6 digits, 30 seconds), which
// every authenticator app reads, and one-time backup codes. The secret is kept
// as it is, since each check computes a code from it; backup codes are only
// kept hashed.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

const (
	// BackupCodes is how many backup codes an account gets at once.
	BackupCodes = 10
	// TwoFactorSetupTTL is how long a setup waits for its first code.
	TwoFactorSetupTTL = 10 * time.Minute

	totpIssuer  = "Melaio Vault"
	totpDigits  = 6
	totpPeriod  = 30 // seconds
	totpSkew    = 1  // steps accepted before and after the current one
	totpKeyLen  = 20 // bytes, as RFC 4226 recommends
	backupBytes = 10 // 80 random bits: 16 characters
)

var (
	ErrTwoFactorOn    = errors.New("two-step verification is already on")
	ErrTwoFactorOff   = errors.New("two-step verification is off")
	ErrTwoFactorSetup = errors.New("that setup has expired: start again")
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// randomBase32 is n random bytes in base32.
func randomBase32(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return b32.EncodeToString(b)
}

// totpStep is the number of the 30-second step t is in.
func totpStep(t time.Time) int64 { return t.Unix() / totpPeriod }

// totpCode is the code of one step (RFC 6238, over HOTP of RFC 4226).
func totpCode(key []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000)
}

// totpMatch finds the step code belongs to: the current one or one on either
// side, and always after last, the step of the last code used.
func totpMatch(secret, code string, now time.Time, last int64) (int64, bool) {
	key, err := b32.DecodeString(secret)
	if err != nil {
		return 0, false
	}
	at := totpStep(now)
	for step := at - totpSkew; step <= at+totpSkew; step++ {
		if step > last && subtle.ConstantTimeCompare([]byte(totpCode(key, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// cleanCode drops the spaces and dashes people type in codes and keys.
func cleanCode(code string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code)))
}

// TwoFactorURI is the otpauth:// address an authenticator app reads from the
// QR code.
func TwoFactorURI(email, secret string) string {
	issuer := url.PathEscape(totpIssuer) // %20, not +: some apps show a + as it is
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d",
		issuer, url.PathEscape(email), url.QueryEscape(secret), issuer, totpDigits, totpPeriod)
}

// oneRow returns none unless the statement changed exactly one row.
func oneRow(res sql.Result, err, none error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return none
	}
	return nil
}

// twoFactorKey is the limiter's key for an account's two-factor settings.
func twoFactorKey(userID string) string { return "two-factor|" + userID }

// confirmPassword checks the password a two-factor change asks for; failures
// count like failed sign-ins.
func (s *Service) confirmPassword(ctx context.Context, userID, password string) error {
	key := twoFactorKey(userID)
	if s.limiter.Blocked(key) {
		return ErrTooManyAttempts
	}
	err := s.VerifyUserPassword(ctx, userID, password)
	if errors.Is(err, ErrWrongPassword) {
		s.limiter.Fail(key)
	}
	if err == nil {
		s.limiter.Reset(key)
	}
	return err
}

// TwoFactorOn reports whether userID has two-step verification on.
func (s *Service) TwoFactorOn(ctx context.Context, userID string) (bool, error) {
	var n int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM two_factor WHERE user_id = ? AND enabled_at IS NOT NULL`), userID).Scan(&n)
	return n > 0, err
}

// BeginTwoFactor checks the password and starts a setup: it returns a new
// secret, which replaces the one of a setup left unfinished. Nothing is on
// until EnableTwoFactor.
func (s *Service) BeginTwoFactor(ctx context.Context, userID, password string) (string, error) {
	if err := s.confirmPassword(ctx, userID, password); err != nil {
		return "", err
	}
	secret := randomBase32(totpKeyLen)
	res, err := s.st.DB.ExecContext(ctx, s.q(`INSERT INTO two_factor (user_id, secret, created_at) VALUES (?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET secret = excluded.secret, last_step = 0, created_at = excluded.created_at
WHERE two_factor.enabled_at IS NULL`), userID, secret, s.stamp(0))
	if err := oneRow(res, err, ErrTwoFactorOn); err != nil {
		return "", err
	}
	return secret, nil
}

// EnableTwoFactor turns two-step verification on once code is right for the
// setup's secret, and returns the backup codes, which are shown this once. The
// caller sends the secret back: only who typed the password has seen it.
func (s *Service) EnableTwoFactor(ctx context.Context, userID, secret, code string) ([]string, error) {
	key := twoFactorKey(userID)
	if s.limiter.Blocked(key) {
		return nil, ErrTooManyAttempts
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var want string
	var on int
	var created any
	err = tx.QueryRowContext(ctx, s.q(`SELECT secret, CASE WHEN enabled_at IS NULL THEN 0 ELSE 1 END, created_at FROM two_factor WHERE user_id = ?`), userID).
		Scan(&want, &on, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTwoFactorSetup
	}
	if err != nil {
		return nil, err
	}
	if on != 0 {
		return nil, ErrTwoFactorOn
	}
	if store.TimeText(created) <= s.stamp(-TwoFactorSetupTTL) ||
		subtle.ConstantTimeCompare([]byte(cleanCode(secret)), []byte(want)) != 1 {
		return nil, ErrTwoFactorSetup
	}
	step, ok := totpMatch(want, cleanCode(code), s.now(), 0)
	if !ok {
		s.limiter.Fail(key)
		return nil, ErrBadCode
	}
	res, err := tx.ExecContext(ctx, s.q(`UPDATE two_factor SET enabled_at = ?, last_step = ? WHERE user_id = ? AND secret = ? AND enabled_at IS NULL`),
		s.stamp(0), step, userID, want)
	if err := oneRow(res, err, ErrTwoFactorSetup); err != nil {
		return nil, err
	}
	codes, err := s.replaceBackupCodes(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.limiter.Reset(key)
	return codes, nil
}

// DisableTwoFactor turns two-step verification off after checking the
// password; the secret and the backup codes go.
func (s *Service) DisableTwoFactor(ctx context.Context, userID, password string) error {
	if err := s.confirmPassword(ctx, userID, password); err != nil {
		return err
	}
	// The backup codes go with the row (ON DELETE CASCADE).
	res, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM two_factor WHERE user_id = ? AND enabled_at IS NOT NULL`), userID)
	return oneRow(res, err, ErrTwoFactorOff)
}

// NewBackupCodes replaces the backup codes after checking the password: the
// old ones stop working.
func (s *Service) NewBackupCodes(ctx context.Context, userID, password string) ([]string, error) {
	if err := s.confirmPassword(ctx, userID, password); err != nil {
		return nil, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Changes nothing: it checks two-step verification is on and locks the row,
	// so two requests at once can't leave two sets of codes.
	res, err := tx.ExecContext(ctx, s.q(`UPDATE two_factor SET last_step = last_step WHERE user_id = ? AND enabled_at IS NOT NULL`), userID)
	if err := oneRow(res, err, ErrTwoFactorOff); err != nil {
		return nil, err
	}
	codes, err := s.replaceBackupCodes(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	return codes, tx.Commit()
}

// replaceBackupCodes makes a new set of backup codes, XXXX-XXXX-XXXX-XXXX, and
// keeps only their hashes.
func (s *Service) replaceBackupCodes(ctx context.Context, tx *sql.Tx, userID string) ([]string, error) {
	if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM two_factor_backup_code WHERE user_id = ?`), userID); err != nil {
		return nil, err
	}
	codes := make([]string, 0, BackupCodes)
	for range BackupCodes {
		c := randomBase32(backupBytes)
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO two_factor_backup_code (user_id, code_hash) VALUES (?, ?)`), userID, codeHash(userID, c)); err != nil {
			return nil, err
		}
		codes = append(codes, c[:4]+"-"+c[4:8]+"-"+c[8:12]+"-"+c[12:])
	}
	return codes, nil
}

// VerifyTwoFactor checks a code of an account with two-step verification on,
// and uses it up: 6 digits are the app's code, anything else a backup code.
// Counting failures is the caller's.
func (s *Service) VerifyTwoFactor(ctx context.Context, userID, code string) error {
	code = cleanCode(code)
	var secret string
	var last int64
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT secret, last_step FROM two_factor WHERE user_id = ? AND enabled_at IS NOT NULL`), userID).Scan(&secret, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTwoFactorOff
	}
	if err != nil {
		return err
	}
	if len(code) != totpDigits {
		res, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM two_factor_backup_code WHERE user_id = ? AND code_hash = ?`), userID, codeHash(userID, code))
		return oneRow(res, err, ErrBadCode)
	}
	step, ok := totpMatch(secret, code, s.now(), last)
	if !ok {
		return ErrBadCode
	}
	// last_step < step: of two requests with one code at once, one gets in.
	res, err := s.st.DB.ExecContext(ctx, s.q(`UPDATE two_factor SET last_step = ? WHERE user_id = ? AND enabled_at IS NOT NULL AND last_step < ?`), step, userID, step)
	return oneRow(res, err, ErrBadCode)
}
