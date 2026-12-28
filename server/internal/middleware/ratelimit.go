package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/zoff-music/vibes-backend/internalerror"
	"github.com/zoff-music/vibes-backend/server/internal/helper"
	"github.com/zoff-music/vibes-backend/vibe"
)

type RateLimitMiddleware struct {
	Enabled        bool
	RequiredRoutes map[string]bool
	Checker        vibe.RateLimitChecker
	Policies       map[string]vibe.RateLimitPolicy
	MCPPolicies    map[string]vibe.RateLimitPolicy
}

func (m *RateLimitMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		routeName := mux.CurrentRoute(r).GetName()
		session, hasSession := helper.GetSessionFromContext(r.Context())
		agent := hasSession && session.MCP
		if !m.RequiredRoutes[routeName] && !m.Enabled && !agent {
			next.ServeHTTP(w, r)
			return
		}

		policy, ok := m.Policies[routeName]
		if agent {
			override, found := m.MCPPolicies[routeName]
			if found {
				policy, ok = override, true
			}
		}
		if !ok {
			policy = vibe.RateLimitPolicy{
				Rate:  rateLimitDefaultRate,
				Limit: rateLimitDefaultLimit,
			}
		}

		bucket := policy.ProviderBuckets[mux.Vars(r)["provider"]]
		if bucket == "" {
			bucket = policy.Bucket
		}
		if bucket == "" {
			bucket = routeName
		}

		if policy.Rate <= 0 || policy.Limit <= 0 || policy.Rate/time.Duration(policy.Limit) < time.Microsecond {
			log.Printf("RateLimitMiddleware: invalid route policy")
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		ipLimit := policy.IPLimit
		if ipLimit == 0 {
			ipLimit = policy.Limit * rateLimitIPMultiplier
		}
		if ipLimit < 0 {
			log.Printf("RateLimitMiddleware: invalid IP policy")
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		if policy.GlobalLimit < 0 ||
			(policy.GlobalLimit > 0 && policy.GlobalRate <= 0) {
			log.Printf("RateLimitMiddleware: invalid global policy")
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		clientIP := helper.ClientIP(r)
		if agent || routeName == "MCP" {
			clientIP = helper.MCPNetwork(r)
		}
		deviceIdentity := strings.Join(
			[]string{clientIP, strings.TrimSpace(r.UserAgent())},
			"\x00",
		)
		if hasSession && session.UserID != "" {
			deviceIdentity = session.UserID
		}

		request := vibe.RateLimitRequest{
			RouteName:      bucket,
			IdentityHash:   hashRateLimitIdentity(deviceIdentity),
			IPIdentityHash: hashRateLimitIdentity(clientIP),
			Rate:           policy.Rate,
			Limit:          policy.Limit,
			IPLimit:        ipLimit,
		}
		checks := []vibe.RateLimitRequest{request}
		if policy.GlobalLimit > 0 {
			globalRequest := vibe.RateLimitRequest{
				RouteName:      bucket,
				IdentityHash:   rateLimitGlobalIdentity,
				IPIdentityHash: rateLimitGlobalIdentity,
				Rate:           policy.GlobalRate,
				Limit:          policy.GlobalLimit,
				IPLimit:        policy.GlobalLimit,
			}
			// A denied agent must not exhaust the shared media verification
			// allowance. Keep the existing global-first order for generation.
			if agent {
				checks = append(checks, globalRequest)
			} else {
				checks = []vibe.RateLimitRequest{globalRequest, request}
			}
		}
		for _, check := range checks {
			result, err := m.Checker.CheckRateLimit(r.Context(), check)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					w.WriteHeader(statusClientClosedRequest)
					return
				}
				log.Printf("RateLimitMiddleware: error checking limit: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}

			if !result.Allowed {
				retryAfter := max(result.RetryAfter, time.Second)
				retryAfterSeconds := (retryAfter + time.Second - 1) / time.Second
				body, err := json.Marshal(internalerror.ErrorCodeResponseBody{
					Namespace: "vibes-backend",
					Error:     "rate_limit",
					Message:   "Too many requests. Please wait and try again.",
					Propagate: true,
				})
				if err != nil {
					log.Printf("RateLimitMiddleware: error marshalling rate limit response: %v", err)
					http.Error(w, "internal server error", http.StatusInternalServerError)
					return
				}
				w.Header().Set("Retry-After", strconv.FormatInt(int64(retryAfterSeconds), 10))
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-preserve-error", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				_, writeErr := w.Write(body)
				if writeErr != nil && r.Context().Err() == nil {
					log.Printf("error writing response in Middleware: %v", writeErr)
				}
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func hashRateLimitIdentity(parts ...string) string {
	hash := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	identityHash := hex.EncodeToString(hash[:])

	return identityHash
}

const rateLimitIPMultiplier = 10
const rateLimitDefaultRate = time.Minute
const rateLimitDefaultLimit = 60
const rateLimitGlobalIdentity = "ZOFF:GLOBAL"
