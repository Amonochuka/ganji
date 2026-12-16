package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type passwordResetSend struct {
	email string
	name  string
	token string
}

type fakePasswordResetMailer struct {
	err  error
	sent chan passwordResetSend

	mu    sync.Mutex
	calls []passwordResetSend
}

func (m *fakePasswordResetMailer) Enabled() bool {
	return true
}

func (m *fakePasswordResetMailer) SendPasswordReset(_ context.Context, recipientEmail, recipientName, resetToken string) error {
	call := passwordResetSend{email: recipientEmail, name: recipientName, token: resetToken}
	m.mu.Lock()
	m.calls = append(m.calls, call)
	m.mu.Unlock()
	if m.sent != nil {
		select {
		case m.sent <- call:
		default:
		}
	}
	return m.err
}

func (m *fakePasswordResetMailer) callsSnapshot() []passwordResetSend {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]passwordResetSend(nil), m.calls...)
}

type blockingPasswordResetMailer struct {
	started chan struct{}
	release chan struct{}
}

func (m *blockingPasswordResetMailer) Enabled() bool {
	return true
}

func (m *blockingPasswordResetMailer) SendPasswordReset(_ context.Context, _, _, _ string) error {
	close(m.started)
	<-m.release
	return nil
}

type fakeResetToken struct {
	userID    string
	tokenHash string
	createdAt time.Time
	usedAt    *time.Time
}

type fakePasswordResetRepository struct {
	mu sync.Mutex

	users  map[string]*User
	tokens []*fakeResetToken

	storeErr      error
	deleteErr     error
	invalidateErr error

	storeCreatedAt  time.Time
	storeCreatedAts []time.Time

	storeCalls      int
	deleteCalls     int
	invalidateCalls int
}

func newFakePasswordResetRepository(user *User) *fakePasswordResetRepository {
	repo := &fakePasswordResetRepository{tokens: []*fakeResetToken{}}
	if user != nil {
		repo.users = map[string]*User{user.Email: user}
	}
	return repo
}

func (f *fakePasswordResetRepository) FindByEmail(_ context.Context, email string) (*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	user, ok := f.users[email]
	if !ok || user == nil {
		return nil, nil
	}
	clone := *user
	return &clone, nil
}

func (f *fakePasswordResetRepository) StorePasswordResetToken(_ context.Context, token *StoredPasswordResetToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.storeCalls++
	if f.storeErr != nil {
		return f.storeErr
	}

	createdAt := f.storeCreatedAt
	if len(f.storeCreatedAts) > 0 {
		createdAt = f.storeCreatedAts[0]
		f.storeCreatedAts = f.storeCreatedAts[1:]
	}
	if createdAt.IsZero() {
		createdAt = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.storeCalls) * time.Hour)
	}

	token.ID = fmt.Sprintf("reset-token-%d", f.storeCalls)
	token.CreatedAt = createdAt
	f.tokens = append(f.tokens, &fakeResetToken{
		userID:    token.UserID,
		tokenHash: token.TokenHash,
		createdAt: createdAt,
	})
	return nil
}

func (f *fakePasswordResetRepository) DeletePasswordResetToken(_ context.Context, tokenHash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.deleteCalls++
	if f.deleteErr != nil {
		return f.deleteErr
	}

	kept := f.tokens[:0]
	for _, token := range f.tokens {
		if token.tokenHash == tokenHash && token.usedAt == nil {
			continue
		}
		kept = append(kept, token)
	}
	f.tokens = kept
	return nil
}

func (f *fakePasswordResetRepository) InvalidatePasswordResetTokensExcept(_ context.Context, userID, tokenHash string, createdAt time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.invalidateCalls++
	if f.invalidateErr != nil {
		return f.invalidateErr
	}

	now := time.Now()
	for _, token := range f.tokens {
		if token.userID == userID && token.tokenHash != tokenHash && token.usedAt == nil && token.createdAt.Before(createdAt) {
			usedAt := now
			token.usedAt = &usedAt
		}
	}
	return nil
}

func (f *fakePasswordResetRepository) tokenByHash(tokenHash string) *fakeResetToken {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, token := range f.tokens {
		if token.tokenHash == tokenHash {
			clone := *token
			return &clone
		}
	}
	return nil
}

func (f *fakePasswordResetRepository) tokenCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.tokens)
}

func newPasswordResetTestService(repo passwordResetRepository, mailer PasswordResetMailer) *Service {
	service := NewService(nil, nil, mailer)
	service.passwordResetRepo = repo
	return service
}

func TestForgotPasswordHandlerReturnsSameGenericResponseForEveryEmail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	user := &User{ID: "user-1", Email: "known@example.com", DisplayName: "Ada"}

	service := newPasswordResetTestService(newFakePasswordResetRepository(user), &fakePasswordResetMailer{})
	handler := NewHandler(service)
	router := gin.New()
	router.POST("/auth/forgot-password", handler.ForgotPassword)

	var firstBody string
	for _, email := range []string{"known@example.com", "unknown@example.com"} {
		body := fmt.Sprintf(`{"email":%q}`, email)
		req := httptest.NewRequest(http.MethodPost, "/auth/forgot-password", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200; body = %s", email, rec.Code, rec.Body.String())
		}
		if firstBody == "" {
			firstBody = rec.Body.String()
			continue
		}
		if rec.Body.String() != firstBody {
			t.Fatalf("responses differ: %q != %q", rec.Body.String(), firstBody)
		}
	}
}

func TestForgotPasswordDoesNotWaitForEmailDelivery(t *testing.T) {
	user := &User{ID: "user-1", Email: "user@example.com", DisplayName: "Ada"}
	mailer := &blockingPasswordResetMailer{started: make(chan struct{}, 1), release: make(chan struct{})}
	service := newPasswordResetTestService(newFakePasswordResetRepository(user), mailer)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go service.RunPasswordResetWorker(ctx)

	done := make(chan error, 1)
	go func() {
		done <- service.ForgotPassword(ctx, user.Email)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ForgotPassword returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("ForgotPassword waited for email delivery")
	}

	select {
	case <-mailer.started:
	case <-time.After(time.Second):
		t.Fatal("password reset worker did not send email")
	}
	close(mailer.release)
}

func TestPasswordResetWorkerKeepsOlderTokenWhenSendFails(t *testing.T) {
	base := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	user := &User{ID: "user-1", Email: "user@example.com", DisplayName: "Ada"}
	repo := newFakePasswordResetRepository(user)
	repo.tokens = append(repo.tokens, &fakeResetToken{
		userID:    user.ID,
		tokenHash: "old-hash",
		createdAt: base,
	})
	repo.storeCreatedAt = base.Add(time.Hour)

	mailer := &fakePasswordResetMailer{err: errors.New("smtp down")}
	service := newPasswordResetTestService(repo, mailer)
	service.processPasswordResetJob(context.Background(), passwordResetJob{Email: user.Email})

	if calls := mailer.callsSnapshot(); len(calls) != 1 {
		t.Fatalf("email calls = %d, want 1", len(calls))
	}
	if repo.deleteCalls != 1 {
		t.Fatalf("delete calls = %d, want 1", repo.deleteCalls)
	}
	if repo.invalidateCalls != 0 {
		t.Fatalf("invalidate calls = %d, want 0", repo.invalidateCalls)
	}
	if token := repo.tokenByHash("old-hash"); token == nil || token.usedAt != nil {
		t.Fatalf("older reset token should remain unused: %#v", token)
	}
	if count := repo.tokenCount(); count != 1 {
		t.Fatalf("token count = %d, want 1", count)
	}
}

func TestPasswordResetWorkerInvalidatesOnlyOlderTokens(t *testing.T) {
	base := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	user := &User{ID: "user-1", Email: "user@example.com", DisplayName: "Ada"}
	repo := newFakePasswordResetRepository(user)
	repo.tokens = append(repo.tokens,
		&fakeResetToken{userID: user.ID, tokenHash: "old-hash", createdAt: base},
		&fakeResetToken{userID: user.ID, tokenHash: "future-hash", createdAt: base.Add(2 * time.Hour)},
	)
	repo.storeCreatedAt = base.Add(time.Hour)

	mailer := &fakePasswordResetMailer{}
	service := newPasswordResetTestService(repo, mailer)
	service.processPasswordResetJob(context.Background(), passwordResetJob{Email: user.Email})

	calls := mailer.callsSnapshot()
	if len(calls) != 1 {
		t.Fatalf("email calls = %d, want 1", len(calls))
	}
	newHash := hashPasswordResetToken(calls[0].token)
	if token := repo.tokenByHash("old-hash"); token == nil || token.usedAt == nil {
		t.Fatalf("older reset token should be invalidated: %#v", token)
	}
	if token := repo.tokenByHash("future-hash"); token == nil || token.usedAt != nil {
		t.Fatalf("newer concurrent reset token should remain unused: %#v", token)
	}
	if token := repo.tokenByHash(newHash); token == nil || token.usedAt != nil {
		t.Fatalf("new reset token should remain unused: %#v", token)
	}
}

func TestPasswordResetWorkerKeepsNewerTokenWhenOlderRequestFinishesLast(t *testing.T) {
	base := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	user := &User{ID: "user-1", Email: "user@example.com", DisplayName: "Ada"}
	repo := newFakePasswordResetRepository(user)
	repo.storeCreatedAts = []time.Time{base.Add(2 * time.Hour), base.Add(time.Hour)}

	mailer := &fakePasswordResetMailer{}
	service := newPasswordResetTestService(repo, mailer)
	service.processPasswordResetJob(context.Background(), passwordResetJob{Email: user.Email})
	service.processPasswordResetJob(context.Background(), passwordResetJob{Email: user.Email})

	calls := mailer.callsSnapshot()
	if len(calls) != 2 {
		t.Fatalf("email calls = %d, want 2", len(calls))
	}
	newerHash := hashPasswordResetToken(calls[0].token)
	if token := repo.tokenByHash(newerHash); token == nil || token.usedAt != nil {
		t.Fatalf("newer reset token should remain usable: %#v", token)
	}
}
