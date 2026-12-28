package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

type SessionMiddleware struct {
	MCPKeys                    vibe.AccessTokenFetcher
	CastRouteNames             map[string]bool
	RemoteRouteNames           map[string]bool
	RemoteRoomRouteNames       map[string]bool
	Secret                     string
	CookieMaxAge               time.Duration
	CastTokenSecret            string
	EmbedBasePath              string
	RemoteControlAuthenticator vibe.RemoteControlAuthenticatorV2
}

// Middleware extracts the appropriate session cookie or creates a new one.
func (m *SessionMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1) If caller provides a Bearer token, it must be valid (no silent fallback).
		authz := r.Header.Get("Authorization")
		if authz != "" {
			currentRoute := mux.CurrentRoute(r)
			if currentRoute == nil || !m.CastRouteNames[currentRoute.GetName()] {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}

			if !strings.HasPrefix(authz, "Bearer ") {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			token := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
			if token == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			castPayload, err := helper.VerifyCastToken(m.CastTokenSecret, token, time.Now())
			if err != nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			payload := vibe.SessionPayload{
				UserID:     castPayload.UserID,
				AuthType:   "cast",
				CastRoomID: castPayload.RoomID,
			}

			// Prevent a cast token for room A from being used against room B endpoints.
			vars := mux.Vars(r)
			if vars != nil {
				roomID, ok := vars["id"]
				if ok && roomID != "" && roomID != payload.CastRoomID {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}

			ctx := context.WithValue(r.Context(), helper.SessionKey, payload)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		remoteID := strings.TrimSpace(r.Header.Get(remoteRequestHeader))
		if remoteID != "" {
			currentRoute := mux.CurrentRoute(r)
			if currentRoute == nil {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}

			routeName := currentRoute.GetName()
			if !m.RemoteRouteNames[routeName] {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}

			controllerToken := strings.TrimSpace(r.Header.Get(remoteSessionHeader))
			if controllerToken == "" {
				cookie, err := r.Cookie(remoteSessionCookieName)
				if err != nil || cookie.Value == "" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				controllerToken = cookie.Value
			}

			controllerTokenHash := helper.HashRemoteCredential(m.Secret, controllerToken)
			remote, err := m.RemoteControlAuthenticator.AuthenticateRemoteControlV2(
				r.Context(),
				remoteID,
				controllerTokenHash,
			)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					w.WriteHeader(statusClientClosedRequest)
					return
				}
				log.Printf("SessionMiddleware: error authenticating remote control: %v", err)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if remote.IsEmpty() {
				http.Error(w, "remote machine is unavailable", http.StatusUnauthorized)
				return
			}

			if m.RemoteRoomRouteNames[routeName] {
				vars := mux.Vars(r)
				roomID := vars["id"]
				if roomID == "" || roomID != remote.CurrentRoomID {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}

			payload := vibe.SessionPayload{
				UserID:       remote.OwnerUserID,
				AuthType:     "remote",
				RemoteID:     remote.ID,
				RemoteRoomID: remote.CurrentRoomID,
				EventOrigin:  vibe.RoomEventOriginRemote,
			}
			ctx := context.WithValue(r.Context(), helper.SessionKey, payload)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// 2) Otherwise, use the isolated signed cookie session (or create a new one).
		embedRequest := r.Header.Get(embedRequestHeader) == embedRequestHeaderValue
		if !embedRequest {
			embedBasePath := "/" + strings.Trim(m.EmbedBasePath, "/")
			referer := r.Referer()
			if referer != "" {
				refererURL, err := url.Parse(referer)
				if err != nil {
					log.Printf("SessionMiddleware: error parsing referer in Middleware: %v", err)
				}
				if err == nil && (refererURL.Path == embedBasePath || strings.HasPrefix(refererURL.Path, embedBasePath+"/")) {
					embedRequest = true
				}
			}
		}

		cookieName := sessionCookieName
		sameSite := http.SameSiteLaxMode
		if embedRequest {
			cookieName = embedSessionCookieName
			sameSite = http.SameSiteNoneMode
		}

		payload, ok := m.extractSession(r, cookieName)
		if !ok {
			createdPayload, err := m.createNewSession(w, cookieName, sameSite)
			if err != nil {
				log.Printf("SessionMiddleware: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			payload = *createdPayload
		} else {
			err := m.setSessionCookie(w, cookieName, sameSite, payload)
			if err != nil {
				log.Printf("SessionMiddleware: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
		}

		payload.Embed = embedRequest
		ctx := context.WithValue(r.Context(), helper.SessionKey, payload)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// MCP accepts only keys issued by the platform. Discovery and reads get a
// read-only placeholder, never a new user. No HTTP or MCP cookie is issued.
func (m *SessionMiddleware) MCP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Header.Get(remoteRequestHeader) != "" || r.Header.Get(remoteSessionHeader) != "" {
			http.Error(w, "unsupported agent credentials", http.StatusForbidden)
			return
		}

		keys := r.Header.Values("X-Zoff-Agent-Key")
		authorization := r.Header.Values("Authorization")
		if len(authorization) != 0 {
			if len(authorization) != 1 || len(keys) != 0 || !strings.HasPrefix(authorization[0], "Bearer "+vibe.MCPKeyPrefix) {
				http.Error(w, "unsupported agent credentials", http.StatusForbidden)
				return
			}
			keys = []string{strings.TrimPrefix(authorization[0], "Bearer ")}
		}
		if len(keys) > 1 {
			http.Error(w, "ambiguous agent credentials", http.StatusBadRequest)
			return
		}

		session := vibe.SessionPayload{
			UserID:   uuid.Nil.String(),
			AuthType: "cookie",
			MCP:      true,
		}
		if len(keys) == 1 {
			credential, scoped := strings.CutPrefix(keys[0], vibe.MCPKeyPrefix)
			id, token, paired := strings.Cut(credential, ".")
			parsed, err := uuid.Parse(id)
			if !scoped || !paired || len(token) < 26 || len(token) > 128 || err != nil || parsed.String() != id {
				http.Error(w, "invalid agent key", http.StatusUnauthorized)
				return
			}
			grant, err := m.MCPKeys.GetAccessToken(r.Context(), id, vibe.MCPProvider)
			if err != nil {
				http.Error(w, "agent authentication unavailable", http.StatusServiceUnavailable)
				return
			}
			if grant.IsEmpty() || grant.UserID != id || grant.Provider != vibe.MCPProvider ||
				!grant.ExpiresAt.After(time.Now()) || !hmac.Equal([]byte(grant.AccessToken), []byte(helper.MCPKeyHash(keys[0]))) {
				http.Error(w, "invalid agent key", http.StatusUnauthorized)
				return
			}
			session.UserID = grant.UserID
		}

		signed, err := m.sessionValue(session)
		if err != nil {
			http.Error(w, "could not establish agent session", http.StatusInternalServerError)
			return
		}

		agent := vibe.MCPSession{
			Cookie:      sessionCookieName + "=" + signed,
			IP:          helper.ClientIP(r),
			Established: len(keys) == 1,
		}
		ctx := context.WithValue(r.Context(), helper.SessionKey, session)
		ctx = context.WithValue(ctx, helper.MCPSessionKey, agent)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// MCPBrowser requires an existing platform cookie for key management. It never
// creates a session. CORS validates Origin against the configured site list.
func (m *SessionMiddleware) MCPBrowser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Zoff-Agent-Key") != "" ||
			r.Header.Get(embedRequestHeader) != "" || r.Header.Get(remoteRequestHeader) != "" ||
			r.Header.Get(remoteSessionHeader) != "" {
			http.Error(w, "platform session required", http.StatusForbidden)
			return
		}
		site := r.Header.Get("Sec-Fetch-Site")
		if (site != "" && site != "same-origin") || (r.Method != http.MethodGet && r.Header.Get("Origin") == "") {
			http.Error(w, "platform origin required", http.StatusForbidden)
			return
		}

		browser, ok := m.extractSession(r, sessionCookieName)
		if !ok || browser.MCP || browser.AuthType != "cookie" {
			http.Error(w, "platform session required", http.StatusUnauthorized)
			return
		}

		// The credential delegates this existing room identity, including
		// its votes and room grants. No global admin cookie is forwarded.
		ctx := context.WithValue(r.Context(), helper.SessionKey, browser)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *SessionMiddleware) extractSession(r *http.Request, cookieName string) (vibe.SessionPayload, bool) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return vibe.SessionPayload{}, false
	}

	raw, ok := m.unsign(cookie.Value)
	if !ok {
		log.Printf("SessionMiddleware: cookie signature invalid")
		return vibe.SessionPayload{}, false
	}

	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		log.Printf("SessionMiddleware: invalid base64: %v", err)
		return vibe.SessionPayload{}, false
	}

	var payload vibe.SessionPayload
	err = json.Unmarshal(decoded, &payload)
	if err != nil {
		log.Printf("SessionMiddleware: invalid json: %v", err)
		return vibe.SessionPayload{}, false
	}

	if payload.UserID == "" {
		return vibe.SessionPayload{}, false
	}

	// Backwards compatibility: old cookies may not have AuthType.
	if payload.AuthType == "" {
		payload.AuthType = "cookie"
	}

	return payload, true
}

func (m *SessionMiddleware) createNewSession(w http.ResponseWriter, cookieName string, sameSite http.SameSite) (*vibe.SessionPayload, error) {
	userID := uuid.New().String()
	payload := vibe.SessionPayload{
		UserID:   userID,
		IsNew:    true,
		AuthType: "cookie",
	}

	err := m.setSessionCookie(w, cookieName, sameSite, payload)
	if err != nil {
		return nil, fmt.Errorf("error setting session cookie in createNewSession: %w", err)
	}

	return &payload, nil
}

func (m *SessionMiddleware) setSessionCookie(
	w http.ResponseWriter,
	cookieName string,
	sameSite http.SameSite,
	payload vibe.SessionPayload,
) error {
	signed, err := m.sessionValue(payload)
	if err != nil {
		return fmt.Errorf("error signing cookie in setSessionCookie: %w", err)
	}
	expiresAt := time.Now().Add(m.CookieMaxAge)

	// #nosec G124 -- all session cookies are Secure and HttpOnly; SameSite is restricted to Lax or None above.
	http.SetCookie(w, &http.Cookie{
		Name:        cookieName,
		Value:       signed,
		Path:        "/",
		HttpOnly:    true,
		Secure:      true,
		SameSite:    sameSite,
		Partitioned: sameSite == http.SameSiteNoneMode,
		Expires:     expiresAt,
		MaxAge:      int(m.CookieMaxAge / time.Second),
	})

	return nil
}

func (m *SessionMiddleware) sessionValue(payload vibe.SessionPayload) (string, error) {
	if m.Secret == "" {
		return "", fmt.Errorf("error setting session cookie: signing secret is required")
	}

	sessionJSON, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("error marshaling session in sessionValue: %w", err)
	}

	sessionEncoded := base64.StdEncoding.EncodeToString(sessionJSON)
	signed := m.sign(sessionEncoded)

	return signed, nil
}

func (m *SessionMiddleware) sign(value string) string {
	mac := hmac.New(sha256.New, []byte(m.Secret))
	mac.Write([]byte(value))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return value + "." + signature
}

func (m *SessionMiddleware) unsign(value string) (string, bool) {
	if m.Secret == "" {
		return "", false
	}

	parts := strings.SplitN(value, ".", 2)
	if len(parts) != 2 {
		return "", false
	}

	payload, signature := parts[0], parts[1]
	mac := hmac.New(sha256.New, []byte(m.Secret))
	mac.Write([]byte(payload))
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	valid := hmac.Equal([]byte(signature), []byte(expected))

	return payload, valid
}

const sessionCookieName = "session"
const embedSessionCookieName = "embed_session"
const embedRequestHeader = "X-Zoff-Embed"
const embedRequestHeaderValue = "true"

const remoteRequestHeader = "X-Zoff-Remote-ID"

const remoteSessionHeader = "X-Zoff-Remote-Token"

const remoteSessionCookieName = "remote_session"
