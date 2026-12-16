package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/text/unicode/norm"

	"github.com/Amonochuka/ganji-backend/internal/validate"
)

const (
	passwordResetTTL        = 30 * time.Minute
	passwordResetQueueSize  = 10_000
	passwordResetJobTimeout = 30 * time.Second
)

type PasswordResetMailer interface {
	SendPasswordReset(ctx context.Context, recipientEmail, recipientName, resetToken string) error
}

type passwordResetRepository interface {
	FindByEmail(ctx context.Context, email string) (*User, error)
	StorePasswordResetToken(ctx context.Context, token *StoredPasswordResetToken) error
	DeletePasswordResetToken(ctx context.Context, tokenHash string) error
	InvalidatePasswordResetTokensExcept(ctx context.Context, userID, tokenHash string, createdAt time.Time) error
}

type passwordResetJob struct {
	Email string
}

type Service struct {
	repo                *Repository
	passwordResetRepo   passwordResetRepository
	tokens              *TokenManager
	passwordResetMailer PasswordResetMailer
	passwordResetJobs   chan passwordResetJob
}

func NewService(repo *Repository, tokens *TokenManager, mailers ...PasswordResetMailer) *Service {
	service := &Service{
		repo:              repo,
		passwordResetRepo: repo,
		tokens:            tokens,
		passwordResetJobs: make(chan passwordResetJob, passwordResetQueueSize),
	}
	if len(mailers) > 0 {
		service.passwordResetMailer = mailers[0]
	}
	return service
}

func validatePassword(password string) error {
	if len(password) < 8 {
		return fmt.Errorf("%w: %w", ErrInvalidInput, ErrPasswordTooShort)
	}
	if len(password) > 1024 {
		return fmt.Errorf("%w: password is too long", ErrInvalidInput)
	}
	hasLetter, hasDigit := false, false
	for _, r := range password {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return fmt.Errorf("%w: password must contain a letter and a digit", ErrInvalidInput)
	}
	return nil
}

func (s *Service) Register(ctx context.Context, email, password, displayName string) (*AuthResponse, error) {
	email = validate.NormalizeEmail(email)

	if !validate.IsValidEmail(email) {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, ErrInvalidEmail)
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	if strings.TrimSpace(displayName) == "" {
		return nil, fmt.Errorf("%w: display name is required", ErrInvalidInput)
	}
	if len(displayName) > 80 {
		return nil, fmt.Errorf("%w: display name is too long", ErrInvalidInput)
	}

	taken, err := s.repo.EmailExists(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("checking email availability: %w", err)
	}
	if taken {
		return nil, ErrEmailTaken
	}

	slug, err := s.generateUniqueSlug(ctx, displayName)
	if err != nil {
		return nil, fmt.Errorf("generating slug: %w", err)
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hashing password: %w", err)
	}

	user, err := s.repo.Create(ctx, email, string(passwordHash), strings.TrimSpace(displayName), slug)
	if err != nil {
		return nil, fmt.Errorf("creating user: %w", err)
	}

	return s.issueTokens(ctx, user)
}

func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	email = validate.NormalizeEmail(email)
	if !validate.IsValidEmail(email) {
		return fmt.Errorf("%w: %w", ErrInvalidInput, ErrInvalidEmail)
	}
	if s.passwordResetMailer == nil {
		return ErrPasswordResetUnavailable
	}
	if enabled, ok := s.passwordResetMailer.(interface{ Enabled() bool }); ok && !enabled.Enabled() {
		return ErrPasswordResetUnavailable
	}

	job := passwordResetJob{Email: email}
	select {
	case s.passwordResetJobs <- job:
	default:
		log.Printf("auth: password reset queue full")
	}
	return nil
}

func (s *Service) RunPasswordResetWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-s.passwordResetJobs:
			s.processPasswordResetJob(ctx, job)
		}
	}
}

func (s *Service) processPasswordResetJob(ctx context.Context, job passwordResetJob) {
	if s.passwordResetMailer == nil {
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, passwordResetJobTimeout)
	defer cancel()

	user, err := s.passwordResetRepo.FindByEmail(runCtx, job.Email)
	if err != nil {
		log.Printf("auth: look up user for password reset: %v", err)
		return
	}
	if user == nil {
		return
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		log.Printf("auth: generate password reset token: %v", err)
		return
	}
	resetToken := hex.EncodeToString(buf)
	tokenHash := hashPasswordResetToken(resetToken)
	storedToken := &StoredPasswordResetToken{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(passwordResetTTL),
	}
	if err := s.passwordResetRepo.StorePasswordResetToken(runCtx, storedToken); err != nil {
		log.Printf("auth: store password reset token: %v", err)
		return
	}

	if err := s.passwordResetMailer.SendPasswordReset(runCtx, user.Email, user.DisplayName, resetToken); err != nil {
		log.Printf("auth: send password reset email: %v", err)
		if delErr := s.passwordResetRepo.DeletePasswordResetToken(runCtx, tokenHash); delErr != nil {
			log.Printf("auth: delete undelivered password reset token: %v", delErr)
		}
		return
	}
	if err := s.passwordResetRepo.InvalidatePasswordResetTokensExcept(runCtx, user.ID, tokenHash, storedToken.CreatedAt); err != nil {
		log.Printf("auth: invalidate old password reset tokens: %v", err)
	}
}

func (s *Service) ResetPassword(ctx context.Context, resetToken, password string) error {
	resetToken = strings.TrimSpace(resetToken)
	if resetToken == "" {
		return fmt.Errorf("%w: reset token is required", ErrInvalidInput)
	}
	if err := validatePassword(password); err != nil {
		return err
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}
	if err := s.repo.ResetPassword(ctx, hashPasswordResetToken(resetToken), string(passwordHash)); err != nil {
		return err
	}
	return nil
}

func (s *Service) ChangePassword(ctx context.Context, userID, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}
	return s.repo.UpdatePasswordByUserID(ctx, userID, string(passwordHash))
}

func (s *Service) Authenticate(ctx context.Context, email, password string) (*AuthResponse, error) {
	email = validate.NormalizeEmail(email)

	if !validate.IsValidEmail(email) {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, ErrInvalidEmail)
	}
	if strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("%w: password is required", ErrInvalidInput)
	}

	user, err := s.repo.FindByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("looking up user: %w", err)
	}
	if user == nil {
		return nil, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	return s.issueTokens(ctx, user)
}

// generateUniqueSlug turns a display name into a URL-safe slug and
// appends a numeric suffix if it's already taken (e.g. "juma-codes-2").
func (s *Service) generateUniqueSlug(ctx context.Context, displayName string) (string, error) {
	base := slugify(displayName)

	taken, err := s.repo.SlugExists(ctx, base)
	if err != nil {
		return "", fmt.Errorf("checking slug availability: %w", err)
	}
	if !taken {
		return base, nil
	}

	for i := 0; i < 5; i++ {
		buf := make([]byte, 3)
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generating slug suffix: %w", err)
		}
		slug := base + "-" + hex.EncodeToString(buf)
		taken, err := s.repo.SlugExists(ctx, slug)
		if err != nil {
			return "", fmt.Errorf("checking slug availability: %w", err)
		}
		if !taken {
			return slug, nil
		}
	}

	return "", fmt.Errorf("%w: could not generate a unique slug", ErrInvalidInput)
}

// slugify lowercases, replaces spaces with hyphens, and strips anything
// that isn't a letter, number, or hyphen.
func slugify(name string) string {
	lower := norm.NFD.String(strings.ToLower(strings.TrimSpace(name)))
	var b strings.Builder
	lastWasHyphen := false

	for _, r := range lower {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastWasHyphen = false
		case r == ' ' || r == '-' || r == '_':
			if !lastWasHyphen && b.Len() > 0 {
				b.WriteRune('-')
				lastWasHyphen = true
			}
		}
	}

	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		sum := sha256.Sum256([]byte(strings.TrimSpace(name)))
		slug = "user-" + hex.EncodeToString(sum[:])[:8]
	}
	return slug
}

func hashRefreshToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func hashPasswordResetToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func (s *Service) issueTokens(ctx context.Context, user *User) (*AuthResponse, error) {
	accessToken, err := s.tokens.GenerateAccessToken(user.ID, user.Email, user.IsOperator)
	if err != nil {
		return nil, fmt.Errorf("generating access token: %w", err)
	}

	refreshToken, err := s.tokens.GenerateRefreshToken(user.ID, user.Email)
	if err != nil {
		return nil, fmt.Errorf("generating refresh token: %w", err)
	}

	tokenHash := hashRefreshToken(refreshToken)

	err = s.repo.StoreRefreshToken(ctx, &StoredRefreshToken{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(RefreshTokenTTL()),
	})
	if err != nil {
		return nil, fmt.Errorf("storing refresh token: %w", err)
	}

	return &AuthResponse{
		User:         user,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}

// ApplyOperatorRole promotes the configured operator emails (OPERATOR_EMAILS)
// at startup. Idempotent and safe to call on every boot; unknown emails are
// skipped. Promotions land on the next login's access-token claims.
func (s *Service) ApplyOperatorRole(ctx context.Context, emails []string) error {
	if err := s.repo.PromoteOperators(ctx, emails); err != nil {
		return fmt.Errorf("applying operator role: %w", err)
	}
	return nil
}

func (s *Service) RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	claims, err := s.tokens.VerifyRefreshToken(refreshToken)
	if err != nil {
		return nil, fmt.Errorf("verifying refresh token: %w", err)
	}

	user, err := s.repo.FindByEmail(ctx, claims.Email)
	if err != nil {
		return nil, fmt.Errorf("finding user: %w", err)
	}
	if user == nil {
		return nil, ErrInvalidToken
	}

	tokenHash := hashRefreshToken(refreshToken)

	storedRefreshToken, err := s.repo.FindRefreshToken(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			return nil, ErrInvalidToken
		}
		return nil, fmt.Errorf("finding refresh token: %w", err)
	}

	// Expired token: revoke it and reject the request.
	if time.Now().After(storedRefreshToken.ExpiresAt) {
		if err := s.repo.RevokeRefreshToken(ctx, tokenHash); err != nil {
			return nil, fmt.Errorf("revoking expired refresh token: %w", err)
		}
		return nil, ErrInvalidToken
	}

	// Valid token: revoke it too (rotation).
	if err := s.repo.RevokeRefreshToken(ctx, tokenHash); err != nil {
		return nil, fmt.Errorf("revoking refresh token: %w", err)
	}

	return s.issueTokens(ctx, user)
}

func (s *Service) Logout(ctx context.Context, refreshToken, accessToken string) error {
	_, err := s.tokens.VerifyRefreshToken(refreshToken)
	if err != nil {
		return fmt.Errorf("verifying refresh token: %w", err)
	}

	tokenHash := hashRefreshToken(refreshToken)

	_, err = s.repo.FindRefreshToken(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			return ErrInvalidToken
		}
		return fmt.Errorf("finding refresh token: %w", err)
	}

	if err := s.repo.RevokeRefreshToken(ctx, tokenHash); err != nil {
		return fmt.Errorf("revoking refresh token: %w", err)
	}
	if accessToken != "" {
		claims, err := s.tokens.VerifyAccessToken(accessToken)
		if err == nil && claims.ID != "" {
			expiresAt := time.Now().Add(accessTokenTTL)
			if claims.ExpiresAt != nil {
				expiresAt = claims.ExpiresAt.Time
			}
			if err := s.repo.RevokeAccessToken(ctx, claims.ID, claims.UserID, expiresAt); err != nil {
				return fmt.Errorf("revoking access token: %w", err)
			}
		}
	}
	return nil
}

// GetMe returns the current user's profile by ID. Used for the Settings page.
func (s *Service) GetMe(ctx context.Context, userID string) (*User, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}

	return s.repo.FindByID(ctx, userID)
}
