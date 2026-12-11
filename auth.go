package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofiber/fiber/v3"
	"golang.org/x/oauth2"
)

var (
	oauth2Config *oauth2.Config
	oidcProvider *oidc.Provider
)

func initAuth() error {
	oidcConfig := ConfigInstance.Oidc
	if oidcConfig == nil {
		log.Printf("OIDC not configured, authorization is not available")
		return nil
	}

	ctx := context.Background()

	var err error
	oidcProvider, err = oidc.NewProvider(ctx, oidcConfig.IssuerURL)
	if err != nil {
		return fmt.Errorf("failed to initialize OIDC provider: %w", err)
	}

	scopes := []string{oidc.ScopeOpenID, "profile", "email"}
	if oidcConfig.ExtraScopes != nil {
		scopes = append(scopes, oidcConfig.ExtraScopes...)
	}

	oauth2Config = &oauth2.Config{
		ClientID:     oidcConfig.ClientID,
		ClientSecret: oidcConfig.ClientSecret,
		RedirectURL:  ConfigInstance.Web.PublicURL + "/api/v1/auth/callback",

		// Discovery returns the OAuth2 endpoints.
		Endpoint: oidcProvider.Endpoint(),

		// "openid" is a required scope for OpenID Connect flows.
		Scopes: scopes,
	}

	return nil
}

const (
	CookieName = "session_id"
)

func handleLoginRequest(c fiber.Ctx) error {
	if oauth2Config == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "OIDC not configured"})
	}

	authCodeURL := oauth2Config.AuthCodeURL("state", oauth2.AccessTypeOffline)
	return c.Redirect().Status(fiber.StatusFound).To(authCodeURL)
}

func handleAuthCallback(c fiber.Ctx) error {
	if oauth2Config == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "OIDC not configured"})
	}

	code := c.Query("code")
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Missing code in callback"})
	}

	ctx := context.Background()
	oauth2Token, err := oauth2Config.Exchange(ctx, code)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to exchange token: " + err.Error()})
	}

	// Extract the ID Token from OAuth2 token.
	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "No id_token field in oauth2 token."})
	}

	// Verify the ID Token signature and expiration.
	verifier := oidcProvider.Verifier(&oidc.Config{ClientID: ConfigInstance.Oidc.ClientID})
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to verify ID Token: " + err.Error()})
	}

	// Get the claims
	var claims struct {
		PreferredUsername string `json:"preferred_username"`
		Email             string `json:"email"`
		Sub               string `json:"sub"`
		Sid               string `json:"sid"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to parse claims: " + err.Error()})
	}

	// Fetch standard UserInfo claims to cache them
	userInfo, err := oidcProvider.UserInfo(ctx, oauth2Config.TokenSource(ctx, oauth2Token))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to get user info: " + err.Error()})
	}
	var allClaims map[string]interface{}
	if err := userInfo.Claims(&allClaims); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to parse user info claims: " + err.Error()})
	}
	cachedClaimsJSON, _ := json.Marshal(allClaims)

	db := gormDB

	session := SessionModel{
		ID:           GenerateUUIDv7(),
		Subject:      claims.Sub,
		IdPSessionID: claims.Sid,
		Username:     claims.PreferredUsername,
		AccessToken:  oauth2Token.AccessToken,
		RefreshToken: oauth2Token.RefreshToken,
		CachedClaims: string(cachedClaimsJSON),
		ExpiresAt:    oauth2Token.Expiry,
	}

	if err := db.Create(&session).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create session: " + err.Error()})
	}

	// Set the cookie
	c.Cookie(&fiber.Cookie{
		Name:     CookieName,
		Value:    session.ID,
		Expires:  time.Now().Add(31 * 24 * time.Hour),
		HTTPOnly: true,
		Secure:   false, // set to true if using HTTPS
		SameSite: "Lax",
	})

	return c.Redirect().Status(fiber.StatusFound).To("/")
}

// tabletSessionDuration is how long a kiosk tablet session stays valid.
const tabletSessionDuration = 365 * 24 * time.Hour

// tabletSessionCookie builds the session cookie used for tablet sessions.
func tabletSessionCookie(sessionID string) *fiber.Cookie {
	return &fiber.Cookie{
		Name:     CookieName,
		Value:    sessionID,
		Expires:  time.Now().Add(tabletSessionDuration),
		HTTPOnly: true,
		Secure:   false, // set to true if using HTTPS
		SameSite: "Lax",
	}
}

// ipInTrustedSubnets reports whether the given IP falls inside any of the
// configured tablet trusted subnets (CIDRs).
func ipInTrustedSubnets(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, cidr := range ConfigInstance.Tablet.TrustedSubnets {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			log.Printf("Invalid tablet trusted_subnet %q: %v", cidr, err)
			continue
		}
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// handleTabletAuth grants a long-lived control session to a tablet connecting
// from a trusted subnet. Requests from outside those subnets get 401.
func handleTabletAuth(c fiber.Ctx) error {
	clientIP := c.IP()
	if !ipInTrustedSubnets(clientIP) {
		log.Printf("Tablet auth denied for IP %s (not in a trusted subnet)", clientIP)
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Not in a trusted subnet"})
	}

	// Reuse an existing valid tablet session from this client if the cookie is
	// still good, otherwise mint a new one.
	if cookie := c.Cookies(CookieName); cookie != "" {
		var existing SessionModel
		if err := gormDB.First(&existing, "id = ? AND is_tablet = ?", cookie, true).Error; err == nil {
			c.Cookie(tabletSessionCookie(existing.ID))
			return c.JSON(fiber.Map{"ok": true})
		}
	}

	session := SessionModel{
		ID:        GenerateUUIDv7(),
		Subject:   "tablet",
		Username:  "tablet",
		ExpiresAt: time.Now().Add(tabletSessionDuration),
		IsTablet:  true,
	}
	if err := gormDB.Create(&session).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create session: " + err.Error()})
	}

	c.Cookie(tabletSessionCookie(session.ID))
	log.Printf("Granted tablet session to IP %s", clientIP)
	return c.JSON(fiber.Map{"ok": true})
}

func handleLogout(c fiber.Ctx) error {
	cookie := c.Cookies(CookieName)
	if cookie != "" {
		gormDB.Delete(&SessionModel{}, "id = ?", cookie)
	}

	c.Cookie(&fiber.Cookie{
		Name:    CookieName,
		Value:   "",
		Expires: time.Now().Add(-1 * time.Hour),
	})
	return c.SendStatus(fiber.StatusOK)
}

func handleMe(c fiber.Ctx) error {
	cookie := c.Cookies(CookieName)
	if cookie == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Not logged in"})
	}

	db := gormDB

	var session SessionModel
	if err := db.First(&session, "id = ?", cookie).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid session"})
	}

	// Tablet sessions have no OIDC tokens; return their identity directly.
	if session.IsTablet {
		c.Cookie(tabletSessionCookie(session.ID))
		return c.JSON(fiber.Map{
			"username":                      session.Username,
			"membershipExpirationTimestamp": nil,
			"isTablet":                      true,
		})
	}

	fast := c.Query("fast") == "true"
	if fast && session.CachedClaims != "" {
		var claims map[string]interface{}
		if err := json.Unmarshal([]byte(session.CachedClaims), &claims); err == nil {
			return c.JSON(extractUserInfo(claims))
		}
		// If unmarshal fails, we fall through to the slow path
	}

	claims, err := refreshSessionClaims(&session)
	if errors.Is(err, errTokenRefresh) {
		// Invalidate the session and return 401
		db.Delete(&SessionModel{}, "id = ?", cookie)
		c.ClearCookie(CookieName)
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": err.Error()})
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	// Extend the session cookie
	c.Cookie(&fiber.Cookie{
		Name:     CookieName,
		Value:    session.ID,
		Expires:  time.Now().Add(31 * 24 * time.Hour),
		HTTPOnly: true,
		Secure:   false, // set to true if using HTTPS
		SameSite: "Lax",
	})

	return c.JSON(extractUserInfo(claims))
}

// errTokenRefresh is returned by refreshSessionClaims when the IdP refused to
// refresh the session's token, i.e. the session is no longer valid.
var errTokenRefresh = errors.New("failed to refresh token")

// refreshSessionClaims refreshes the session's OAuth2 token if needed, fetches
// fresh UserInfo claims from the IdP and persists both into the session.
func refreshSessionClaims(session *SessionModel) (map[string]interface{}, error) {
	if oauth2Config == nil {
		return nil, errors.New("OIDC not configured")
	}

	// Reconstruct the token
	token := &oauth2.Token{
		AccessToken:  session.AccessToken,
		RefreshToken: session.RefreshToken,
		Expiry:       session.ExpiresAt,
		TokenType:    "Bearer",
	}

	ctx := context.Background()
	tokenSource := oauth2Config.TokenSource(ctx, token)

	// Get a fresh token (this will refresh if needed)
	newToken, err := tokenSource.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errTokenRefresh, err)
	}

	// Update session if token changed
	if newToken.AccessToken != session.AccessToken {
		session.AccessToken = newToken.AccessToken
		if newToken.RefreshToken != "" {
			session.RefreshToken = newToken.RefreshToken
		}
		session.ExpiresAt = newToken.Expiry
		session.CachedClaims = "" // Invalidate cached claims as we will fetch new ones
		// We don't save yet, we save after fetching new claims
	}

	userInfo, err := oidcProvider.UserInfo(ctx, tokenSource)
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	var claims map[string]interface{}
	if err := userInfo.Claims(&claims); err != nil {
		return nil, fmt.Errorf("failed to parse user info claims: %w", err)
	}

	// Update cached claims
	if claimsJSON, err := json.Marshal(claims); err == nil {
		session.CachedClaims = string(claimsJSON)
	}
	if err := gormDB.Save(session).Error; err != nil {
		log.Printf("Failed to update session with new token: %v", err)
	}

	return claims, nil
}

func extractUserInfo(claims map[string]interface{}) fiber.Map {
	usernameClaim := ConfigInstance.Oidc.UsernameClaim
	if usernameClaim == "" {
		usernameClaim = "preferred_username"
	}

	username, _ := claims[usernameClaim].(string)

	var membershipExpirationTimestamp interface{} = nil
	if ConfigInstance.Oidc.MembershipExpirationTimestampClaim != "" {
		if val, ok := claims[ConfigInstance.Oidc.MembershipExpirationTimestampClaim]; ok {
			membershipExpirationTimestamp = val
		}
	}

	return fiber.Map{
		"username":                      username,
		"membershipExpirationTimestamp": membershipExpirationTimestamp,
	}
}

func AuthMiddleware(c fiber.Ctx) error {
	cookie := c.Cookies(CookieName)
	if cookie == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Not logged in"})
	}

	db := gormDB

	var session SessionModel
	if err := db.First(&session, "id = ?", cookie).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid session"})
	}

	// Store user info in context for downstream handlers
	c.Locals("username", session.Username)
	c.Locals("cached_claims", session.CachedClaims)

	return c.Next()
}

// TabletAuthMiddleware allows only requests carrying a valid tablet session
// cookie (a session minted by handleTabletAuth from a trusted subnet).
func TabletAuthMiddleware(c fiber.Ctx) error {
	cookie := c.Cookies(CookieName)
	if cookie == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Not logged in"})
	}

	var session SessionModel
	if err := gormDB.First(&session, "id = ? AND is_tablet = ?", cookie, true).Error; err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Not a tablet session"})
	}

	return c.Next()
}

// getUserGroups extracts the user's OIDC groups from the cached claims that
// AuthMiddleware stored in c.Locals. It returns an empty slice (not an error)
// when the session carries no claims (e.g. tablet sessions) or no groups claim.
// An error is only returned when the claims JSON is malformed.
func getUserGroups(c fiber.Ctx) ([]string, error) {
	cachedClaimsStr, ok := c.Locals("cached_claims").(string)
	if !ok || cachedClaimsStr == "" {
		return nil, nil
	}

	var claims map[string]interface{}
	if err := json.Unmarshal([]byte(cachedClaimsStr), &claims); err != nil {
		return nil, err
	}

	return groupsFromClaims(claims), nil
}

// groupsFromClaims extracts the configured groups claim as a string slice.
func groupsFromClaims(claims map[string]interface{}) []string {
	groupsClaim := ConfigInstance.Oidc.GroupsClaim
	if groupsClaim == "" {
		groupsClaim = "groups"
	}

	switch v := claims[groupsClaim].(type) {
	case []interface{}:
		groups := make([]string, 0, len(v))
		for _, g := range v {
			if s, ok := g.(string); ok {
				groups = append(groups, s)
			}
		}
		return groups
	case []string:
		return v
	default:
		return nil
	}
}

func DebugAccessAuthMiddleware(c fiber.Ctx) error {
	// Ensure user is authenticated first
	// We check if "username" is set, which AuthMiddleware does.
	// OR we can just check if AuthMiddleware has run.
	// Since we are adding this middleware to specific routes, we assume AuthMiddleware is also applied or called before.
	// But it is safer to just check for the cookie if locals are missing, but let's reuse AuthMiddleware logic if possible.
	// However, AuthMiddleware is best used as a preceding handler.
	// Let's assume AuthMiddleware is chain before this one.

	username := c.Locals("username")
	if username == nil {
		// Try to run AuthMiddleware logic manually if not present?
		// Or just return Unauthorized.
		// For simplicity, let's just return Unauthorized if AuthMiddleware wasn't run.
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Not authenticated"})
	}

	userGroups, err := getUserGroups(c)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to parse claims"})
	}
	if len(userGroups) == 0 {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "No groups in user claims"})
	}

	allowedGroups := ConfigInstance.Oidc.DebugAccessGroups
	if len(allowedGroups) == 0 {
		// If no debug groups are configured, maybe nobody should have access, or everyone?
		// Secure by default: nobody.
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Debug access not configured"})
	}

	hasAccess := false
	for _, allowed := range allowedGroups {
		for _, userGroup := range userGroups {
			if allowed == userGroup {
				hasAccess = true
				break
			}
		}
		if hasAccess {
			break
		}
	}

	if !hasAccess {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Access denied"})
	}

	return c.Next()
}

func handleBackchannelLogout(c fiber.Ctx) error {
	logoutToken := c.FormValue("logout_token")
	if logoutToken == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Missing logout_token"})
	}

	// Verify the logout token
	// It's a JWT. We need to verify signature and claims.
	// The key used to sign it is from the IdP.

	// We need a provider to get the verifier.
	// Assuming initAuth has run and configured things, but we might need to create a new provider instance if we want to be safe,
	// or re-use a global one if we had it. initAuth creates a local provider variable.
	// Let's create a new one.
	ctx := context.Background()

	verifier := oidcProvider.Verifier(&oidc.Config{ClientID: ConfigInstance.Oidc.ClientID})
	token, err := verifier.Verify(ctx, logoutToken)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid logout_token: " + err.Error()})
	}

	var claims struct {
		Sid string `json:"sid"`
		Sub string `json:"sub"`
	}
	if err := token.Claims(&claims); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Failed to parse claims"})
	}

	db := gormDB

	if claims.Sid != "" {
		db.Delete(&SessionModel{}, "id_p_session_id = ?", claims.Sid)
	} else if claims.Sub != "" {
		// If sid is missing, logout all sessions for the user (sub)
		db.Delete(&SessionModel{}, "subject = ?", claims.Sub)
	}

	return c.SendStatus(fiber.StatusOK)
}
