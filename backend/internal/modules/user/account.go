package user

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jeremi16/ressist-api/internal/models"
	"github.com/jeremi16/ressist-api/internal/pkg/text"
	"github.com/jeremi16/ressist-api/internal/shared/middleware"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	googleRevokeURL     = "https://oauth2.googleapis.com/revoke"
	googleRevokeTimeout = 5 * time.Second
)

// DeleteCurrentUser permanently deletes the account and everything stored for
// it. The body must repeat the account's email address:
//
//	{"confirm_email": "name@student.itera.ac.id"}
func (h *Handler) DeleteCurrentUser(c *gin.Context) {
	var req struct {
		ConfirmEmail string `json:"confirm_email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	errMismatch := errors.New("confirm_email does not match")
	var user models.User
	err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		// The lock makes a running sync finish first; the next one finds no
		// user and stores nothing.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(req.ConfirmEmail), user.Email) {
			return errMismatch
		}
		for _, owned := range []any{&models.Event{}, &models.RefreshToken{}, &models.ApiKey{}} {
			if err := tx.Where("user_id = ?", userID).Delete(owned).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ?", userID).Delete(&models.User{}).Error
	})
	if errors.Is(err, errMismatch) {
		c.JSON(http.StatusBadRequest, gin.H{"error": errMismatch.Error()})
		return
	}
	if err != nil {
		h.handleUserError(c, err)
		return
	}

	h.revokeGoogle(c.Request.Context(), &user)
	log.Printf("[user] account deleted user=%s", userID)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// revokeGoogle withdraws our access at Google. Best effort: the tokens are
// already gone from the database, and the user can also do this in their
// Google account.
func (h *Handler) revokeGoogle(ctx context.Context, user *models.User) {
	// Revoking the refresh token ends the whole grant; an access token does too.
	token := text.Dereference(user.GoogleRefreshToken, "")
	if token == "" {
		token = text.Dereference(user.GoogleAccessToken, "")
	}
	if token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), googleRevokeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleRevokeURL, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := h.http.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
	}
	if err != nil {
		log.Printf("[user] google revoke failed user=%s err=%v", user.ID, err)
	}
}
