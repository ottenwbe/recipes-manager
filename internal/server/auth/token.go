// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	log "github.com/sirupsen/logrus"
	"golang.org/x/oauth2"
)

// Token document
type Token struct {
	Token string `json:"token"`
	// RefreshToken is the token that is used to refresh the access token
	RefreshToken string `json:"refresh_token,omitempty"`
}

// NewToken document is created
func NewToken(token string) *Token {
	return &Token{
		Token: token,
	}
}

// IDTokenClaim represents the relevant claims
type IDTokenClaim struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Issuer        string `json:"iss"`
	Subject       string `json:"sub"`
	FirstName     string `json:"given_name,omitempty"`
	LastName      string `json:"family_name,omitempty"`
}

// GetTokenFromCookie returns the token or an error
func GetTokenFromCookie(c interface{ Cookie(string) (string, error) }, provider *oidc.Provider, config *oauth2.Config) (*Token, error) {
	cookie, err := c.Cookie(AuthTokenCookieName)

	if err != nil {
		return nil, err
	}

	verifier := NewIDTokenVerifier(provider, config.ClientID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	idToken, err := verifier.Verify(ctx, cookie)
	if err != nil {
		log.Error(err)
		return nil, err
	}
	if err := CheckIssuer(provider, idToken); err != nil {
		log.Error(err)
		return nil, err
	}

	return NewToken(cookie), err
}

// DeleteTokenCookie by setting the cookie maxAge to -1
func DeleteTokenCookie(w http.ResponseWriter) {
	cookie := &http.Cookie{
		Name:     AuthTokenCookieName,
		Value:    "",
		MaxAge:   -1,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	http.SetCookie(w, cookie)
}

// WriteTokenToCookie stores the token in a cookie
func WriteTokenToCookie(w http.ResponseWriter, oauth2Config *oauth2.Config, provider *oidc.Provider, token *Token) {
	if _, err := ValidateToken(provider, oauth2Config, token); err != nil {
		log.WithField("Token", "WriteTokenToCookie").Error(err)
		return
	}

	accessCookie := &http.Cookie{
		Name:     AuthTokenCookieName,
		Value:    token.Token,
		MaxAge:   12 * 60 * 60, // 12 hours
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	http.SetCookie(w, accessCookie)

	if len(token.RefreshToken) > 0 {
		refreshCookie := &http.Cookie{
			Name:     AuthRefreshTokenCookieName,
			Value:    token.RefreshToken,
			MaxAge:   int(AuthRefreshTokenCookieMaxAge),
			Path:     "/",
			Secure:   true,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		}
		http.SetCookie(w, refreshCookie)
	}

	// Never log the token itself: it is a credential
	log.WithField("Token", "WriteTokenToCookie").Debug("Token written to cookie")
}

// ValidateToken ensures the validity of the token
func ValidateToken(provider *oidc.Provider, config *oauth2.Config, token *Token) (*oidc.IDToken, error) {
	verifier := NewIDTokenVerifier(provider, config.ClientID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	idToken, err := verifier.Verify(ctx, token.Token)
	if err != nil {
		return nil, err
	}
	if err := CheckIssuer(provider, idToken); err != nil {
		return nil, err
	}
	return idToken, nil
}

// GetClaims extracts claims from a token
func GetClaims(provider *oidc.Provider, config *oauth2.Config, token *Token) (*IDTokenClaim, error) {
	idToken, err := ValidateToken(provider, config, token)
	if err != nil {
		log.Error("Could Not Validate ID Token", err)
		return nil, err
	}

	idTokenClaim := &IDTokenClaim{}
	if err := idToken.Claims(idTokenClaim); err != nil {
		log.Error("Could not determine ID Token", err)
		return nil, err
	}

	return idTokenClaim, nil
}
