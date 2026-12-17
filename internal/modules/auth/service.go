package auth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yourorg/presentation-slot-management/internal/modules/user"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// rotateOutcome is the result of a refresh-token rotation attempt. It is a
// value rather than an error on purpose: security outcomes such as reuse
// detection must be committed by the surrounding transaction even though
// the caller maps them to an HTTP 401 afterwards.
type rotateOutcome int

// Rotation outcomes.
const (
	rotateInvalid rotateOutcome = iota // unknown token hash
	rotateReused                       // token was already consumed or revoked
	rotateExpired                      // token is active but past its expiry
	rotateRotated                      // token rotated successfully
)

// dummyPassword is a fixed decoy used to run a real Argon2id verification
// for nonexistent accounts so login latency does not reveal whether an
// email is registered. It is not a secret and never authenticates anyone.
const dummyPassword = "auth-dummy-password-for-timing-equalization"

// Service defines the authentication use cases.
type Service interface {
	Register(ctx context.Context, req RegisterRequest) (RegisterResponse, error)
	Login(ctx context.Context, req LoginRequest) (LoginResponse, error)
	Refresh(ctx context.Context, req RefreshRequest) (RefreshResponse, error)
	Logout(ctx context.Context, rawUserID string, req LogoutRequest) error
	LogoutAll(ctx context.Context, rawUserID string) (LogoutAllResponse, error)
	Profile(ctx context.Context, rawUserID string) (ProfileResponse, error)
}

type service struct {
	tokens    Repository
	users     user.Repository
	tx        database.TxManager
	jwt       *security.JWTManager
	guard     *LoginGuard
	profiles  *ProfileCache
	log       *slog.Logger
	cfg       config.Config
	dummyHash string
}

// NewService creates a new auth Service.
func NewService(
	tokens Repository,
	users user.Repository,
	tx database.TxManager,
	jwt *security.JWTManager,
	guard *LoginGuard,
	profiles *ProfileCache,
	log *slog.Logger,
	cfg config.Config,
) Service {
	dummyHash, err := security.HashPassword(dummyPassword)
	if err != nil {
		// A missing dummy hash only degrades timing equalization; login
		// for real users is unaffected, so start anyway.
		log.Warn("failed to precompute dummy password hash",
			slog.String("error", err.Error()))
	}

	return &service{
		tokens:    tokens,
		users:     users,
		tx:        tx,
		jwt:       jwt,
		guard:     guard,
		profiles:  profiles,
		log:       log,
		cfg:       cfg,
		dummyHash: dummyHash,
	}
}

// Register creates a new account with a hashed password.
func (s *service) Register(
	ctx context.Context,
	req RegisterRequest,
) (RegisterResponse, error) {
	req.Email = normalizeEmail(req.Email)
	email := req.Email

	req.Name = strings.TrimSpace(req.Name)
	if err := ValidateRegisterRequest(req); err != nil {
		return RegisterResponse{}, err
	}
	created, err := s.createAccount(ctx, req.Name, email, req.Password)
	if err != nil {
		return RegisterResponse{}, err
	}

	s.log.Info("user registered",
		slog.String("user_id", created.ID.String()),
		slog.String("email", email),
	)

	return RegisterResponse{
		ID:        created.ID.String(),
		Name:      created.Name,
		Email:     created.Email,
		CreatedAt: created.CreatedAt,
	}, nil
}

// createAccount hashes the password and persists an account.
func (s *service) createAccount(
	ctx context.Context,
	name, email, password string,
) (user.User, error) {
	hash, err := security.HashPassword(password)
	if err != nil {
		return user.User{}, apperrors.NewInternalError(err)
	}

	id, err := utils.NewUUIDv7()
	if err != nil {
		return user.User{}, apperrors.NewInternalError(err)
	}

	var created user.User
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		created, err = s.users.Create(ctx, user.User{
			BaseModel:    utils.BaseModel{ID: id},
			Name:         name,
			Email:        email,
			PasswordHash: hash,
		})
		if err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		if errors.Is(err, user.ErrEmailExists) {
			return user.User{}, apperrors.NewConflictError(
				"a user with this email already exists",
			)
		}
		if apperrors.As(err, new(*apperrors.AppError)) {
			return user.User{}, err
		}

		return user.User{}, apperrors.NewInternalError(err)
	}

	return created, nil
}

// Login verifies credentials, applies rate limiting done by middleware and
// temporary lockout done here, and issues a new access/refresh token pair.
// All credential failures return the same generic error so the endpoint
// never reveals whether an email is registered.
func (s *service) Login(
	ctx context.Context,
	req LoginRequest,
) (LoginResponse, error) {
	req.Email = normalizeEmail(req.Email)
	if err := ValidateLoginRequest(req); err != nil {
		return LoginResponse{}, err
	}
	email := req.Email

	if retryAfter := s.guard.RetryAfter(ctx, email); retryAfter > 0 {
		s.log.Warn("login attempt on locked account",
			slog.String("email", email),
			slog.Duration("retry_after", retryAfter),
		)
		return LoginResponse{}, &LockedError{RetryAfter: retryAfter}
	}

	found, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			// Burn the same Argon2id cost a real verification would take.
			_ = security.ComparePassword(s.dummyHash, req.Password)
			return LoginResponse{}, s.recordLoginFailure(ctx, email, "unknown_user")
		}

		return LoginResponse{}, apperrors.NewInternalError(err)
	}

	if err := security.ComparePassword(found.PasswordHash, req.Password); err != nil {
		return LoginResponse{}, s.recordLoginFailure(ctx, email, "invalid_password")
	}

	// Success: clear failure state and upgrade outdated hash parameters.
	s.guard.Reset(ctx, email)

	response, err := s.issueTokens(ctx, found, req.Password)
	if err != nil {
		return LoginResponse{}, err
	}

	s.log.Info("login successful",
		slog.String("user_id", found.ID.String()),
		slog.String("email", email),
	)

	return response, nil
}

// recordLoginFailure logs the failure, updates the lockout state, and
// returns the generic unauthorized error clients always receive.
func (s *service) recordLoginFailure(ctx context.Context, email, reason string) error {
	lockTTL := s.guard.RecordFailure(ctx, email)
	if lockTTL > 0 {
		s.log.Warn("account temporarily locked",
			slog.String("email", email),
			slog.Duration("lock_duration", lockTTL),
			slog.Int("max_failed_attempts", s.cfg.Auth.MaxFailedAttempts),
		)
		return &LockedError{RetryAfter: lockTTL}
	}

	s.log.Warn("login failed",
		slog.String("email", email),
		slog.String("reason", reason),
	)

	return apperrors.NewUnauthorizedError("invalid email or password")
}

// issueTokens creates the access token and a new refresh-token family in
// one transaction, re-hashing the password first when its parameters are
// outdated.
func (s *service) issueTokens(
	ctx context.Context,
	found user.User,
	plaintext string,
) (LoginResponse, error) {
	needsRehash := security.NeedsRehash(found.PasswordHash)

	accessToken, err := s.jwt.IssueAccessToken(found.ID)
	if err != nil {
		return LoginResponse{}, apperrors.NewInternalError(err)
	}

	raw, _, err := s.startTokenFamily(ctx, found.ID, func(ctx context.Context) error {
		if !needsRehash {
			return nil
		}

		hash, err := security.HashPassword(plaintext)
		if err != nil {
			return err
		}

		_, err = s.users.Update(ctx, found.ID, user.UpdateParams{PasswordHash: &hash})
		return err
	})
	if err != nil {
		return LoginResponse{}, err
	}

	return LoginResponse{
		TokenPair: TokenPair{
			AccessToken:  accessToken,
			RefreshToken: raw,
			TokenType:    "Bearer",
			ExpiresIn:    int64(s.jwt.AccessTokenTTL().Seconds()),
		},
		User: AuthUser{
			ID:    found.ID.String(),
			Name:  found.Name,
			Email: found.Email,
		},
	}, nil
}

// startTokenFamily generates the first refresh token of a new family,
// persists only its hash, and returns the raw token to deliver to the
// client exactly once. Any additional work (e.g. password rehashing) runs
// in the same transaction.
func (s *service) startTokenFamily(
	ctx context.Context,
	userID uuid.UUID,
	additional func(ctx context.Context) error,
) (string, RefreshToken, error) {
	raw, token, err := s.generateToken(userID, nil)
	if err != nil {
		return "", RefreshToken{}, err
	}

	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.users.LockByID(ctx, userID); err != nil {
			return err
		}
		if _, err := s.tokens.Create(ctx, token); err != nil {
			return err
		}

		if additional != nil {
			return additional(ctx)
		}

		return nil
	})
	if err != nil {
		return "", RefreshToken{}, apperrors.NewInternalError(err)
	}

	return raw, token, nil
}

// generateToken creates a new opaque token and its persistence model. It
// performs no database access, so it is safe to call inside an existing
// transaction. When parent is nil a new token family is started with an
// absolute expiry; otherwise the token joins the parent's family and
// inherits its expiry, so a family can never outlive its first token.
func (s *service) generateToken(userID uuid.UUID, parent *RefreshToken) (string, RefreshToken, error) {
	raw, err := security.NewOpaqueToken()
	if err != nil {
		return "", RefreshToken{}, apperrors.NewInternalError(err)
	}

	id, err := utils.NewUUIDv7()
	if err != nil {
		return "", RefreshToken{}, apperrors.NewInternalError(err)
	}

	token := RefreshToken{
		BaseModel: utils.BaseModel{ID: id},
		UserID:    userID,
		TokenHash: security.HashToken(raw),
		Status:    TokenStatusActive,
	}
	if parent == nil {
		token.FamilyID = id
		token.ExpiresAt = time.Now().UTC().Add(s.cfg.JWT.RefreshTokenTTL)
	} else {
		token.FamilyID = parent.FamilyID
		token.ExpiresAt = parent.ExpiresAt
	}

	return raw, token, nil
}

// Refresh atomically rotates a refresh token. The token row is locked
// with FOR UPDATE so concurrent refreshes of the same token serialize:
// the loser observes status consumed and triggers reuse detection, which
// revokes the whole family. Revocations are committed even though the
// request then returns 401, because the outcome is a value, not an error.
func (s *service) Refresh(
	ctx context.Context,
	req RefreshRequest,
) (RefreshResponse, error) {
	if err := ValidateRefreshRequest(req); err != nil {
		return RefreshResponse{}, err
	}
	tokenHash := security.HashToken(req.RefreshToken)

	var outcome rotateOutcome
	var accessToken string
	var newRawToken string

	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		peek, err := s.tokens.GetByHash(ctx, tokenHash)
		if err != nil {
			if errors.Is(err, ErrTokenNotFound) {
				outcome = rotateInvalid
				return nil
			}
			return err
		}
		if _, err = s.users.LockByID(ctx, peek.UserID); err != nil {
			if errors.Is(err, user.ErrNotFound) {
				outcome = rotateInvalid
				return nil
			}
			return err
		}
		stored, err := s.tokens.GetByHashForUpdate(ctx, tokenHash)
		if err != nil {
			if errors.Is(err, ErrTokenNotFound) {
				outcome = rotateInvalid
				return nil
			}
			return err
		}

		if stored.Status != TokenStatusActive {
			revoked, err := s.tokens.RevokeFamily(ctx, stored.FamilyID)
			if err != nil {
				return err
			}

			s.log.Warn("refresh token reuse detected",
				slog.String("user_id", stored.UserID.String()),
				slog.String("family_id", stored.FamilyID.String()),
				slog.Int64("revoked_tokens", revoked),
			)
			outcome = rotateReused
			return nil
		}

		if time.Now().UTC().After(stored.ExpiresAt) {
			outcome = rotateExpired
			return nil
		}

		// Rotate inside the same transaction that holds the row lock:
		// mark the presented token consumed and insert its successor,
		// which inherits the family's absolute expiry.
		raw, nextToken, err := s.generateToken(stored.UserID, &stored)
		if err != nil {
			return err
		}

		if err := s.tokens.Consume(ctx, stored.ID, nextToken.ID); err != nil {
			return err
		}

		if _, err := s.tokens.Create(ctx, nextToken); err != nil {
			return err
		}

		access, err := s.jwt.IssueAccessToken(stored.UserID)
		if err != nil {
			return err
		}

		accessToken = access
		newRawToken = raw
		outcome = rotateRotated
		return nil
	})
	if err != nil {
		return RefreshResponse{}, apperrors.NewInternalError(err)
	}

	switch outcome {
	case rotateRotated:
		return RefreshResponse{
			TokenPair: TokenPair{
				AccessToken:  accessToken,
				RefreshToken: newRawToken,
				TokenType:    "Bearer",
				ExpiresIn:    int64(s.jwt.AccessTokenTTL().Seconds()),
			},
		}, nil
	default:
		return RefreshResponse{}, apperrors.NewUnauthorizedError("invalid refresh token")
	}
}

// Logout revokes the whole family behind the given refresh token. It is
// idempotent: unknown or foreign tokens yield a generic 401 without
// revealing token state.
func (s *service) Logout(
	ctx context.Context,
	rawUserID string,
	req LogoutRequest,
) error {
	userID, err := uuid.Parse(rawUserID)
	if err != nil {
		return apperrors.NewUnauthorizedError("invalid or expired access token")
	}

	tokenHash := security.HashToken(req.RefreshToken)

	var revoked int64
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.users.LockByID(ctx, userID); err != nil {
			return err
		}
		stored, err := s.tokens.GetByHashForUpdate(ctx, tokenHash)
		if err != nil {
			if errors.Is(err, ErrTokenNotFound) {
				return errLogoutUnknownToken
			}
			return err
		}

		if stored.UserID != userID {
			return errLogoutUnknownToken
		}

		revoked, err = s.tokens.RevokeFamily(ctx, stored.FamilyID)
		return err
	})

	switch {
	case err == nil:
	case errors.Is(err, errLogoutUnknownToken):
		return apperrors.NewUnauthorizedError("invalid refresh token")
	default:
		return apperrors.NewInternalError(err)
	}

	if revoked > 0 {
		s.log.Info("refresh token family revoked",
			slog.String("user_id", userID.String()),
			slog.String("reason", "logout"),
			slog.Int64("revoked_tokens", revoked),
		)
	}

	return nil
}

// errLogoutUnknownToken marks a logout attempt with a token that does not
// exist or does not belong to the caller; the transaction commits without
// changes in that case.
var errLogoutUnknownToken = errors.New("auth: unknown logout token")

// LogoutAll revokes every active refresh token family of the user. The
// same logic should be reused by a future password-change use case.
func (s *service) LogoutAll(ctx context.Context, rawUserID string) (LogoutAllResponse, error) {
	userID, err := uuid.Parse(rawUserID)
	if err != nil {
		return LogoutAllResponse{}, apperrors.NewUnauthorizedError("invalid or expired access token")
	}

	var revoked int64
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.users.LockByID(ctx, userID); err != nil {
			return err
		}
		var err error
		revoked, err = s.tokens.RevokeAllForUser(ctx, userID)
		return err
	})
	if err != nil {
		return LogoutAllResponse{}, apperrors.NewInternalError(err)
	}

	if revoked > 0 {
		s.log.Info("all refresh token families revoked",
			slog.String("user_id", userID.String()),
			slog.String("reason", "logout_all"),
			slog.Int64("revoked_tokens", revoked),
		)
	}

	return LogoutAllResponse{RevokedSessions: revoked}, nil
}

// Profile returns the authenticated user's profile through a Redis
// cache-aside layer. Cache failures fall back to the database and never
// fail the request; the cached payload contains no credential material.
func (s *service) Profile(ctx context.Context, rawUserID string) (ProfileResponse, error) {
	userID, err := uuid.Parse(rawUserID)
	if err != nil {
		return ProfileResponse{}, apperrors.NewUnauthorizedError("invalid or expired access token")
	}

	cached, generation, err := s.profiles.Snapshot(ctx, userID)
	if err != nil {
		s.log.Warn("profile cache read failed, falling back to database",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
	}
	if cached != nil {
		return *cached, nil
	}

	found, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return ProfileResponse{}, apperrors.NewNotFoundError("user not found")
		}

		return ProfileResponse{}, apperrors.NewInternalError(err)
	}

	profile := ProfileResponse{
		ID:        found.ID.String(),
		Name:      found.Name,
		Email:     found.Email,
		CreatedAt: found.CreatedAt,
		UpdatedAt: found.UpdatedAt,
	}

	if err := s.profiles.Fill(ctx, userID, generation, profile); err != nil {
		s.log.Warn("profile cache write failed",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
	}

	return profile, nil
}

// normalizeEmail lowercases and trims an email address so uniqueness is
// enforced on a canonical form.
func normalizeEmail(email string) string {
	return user.NormalizeEmail(email)
}
