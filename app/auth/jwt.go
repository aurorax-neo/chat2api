package auth

import (
	"chat2api/app/store"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	AccessTokenTTL  = 24 * time.Hour
	RefreshTokenTTL = 7 * 24 * time.Hour
)

type Claims struct {
	Sub   int64  `json:"sub"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Ver   int    `json:"ver"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

var jwtHeaderB64 = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

func SignAccessToken(secret []byte, u *store.User, ttl time.Duration) (string, error) {
	if len(secret) == 0 || u == nil {
		return "", errors.New("secret and user are required")
	}
	now := time.Now()
	claims := Claims{
		Sub:   u.ID,
		Email: u.Email,
		Role:  u.Role,
		Ver:   u.TokenVersion,
		Iat:   now.Unix(),
		Exp:   now.Add(ttl).Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payload)
	signingInput := jwtHeaderB64 + "." + payloadB64
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(signingInput))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sigB64, nil
}

func ParseAccessToken(secret []byte, token string) (*Claims, error) {
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed jwt")
	}
	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(expectedSig, gotSig) {
		return nil, errors.New("invalid jwt signature")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid jwt header")
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(headerBytes, &hdr) != nil || hdr.Alg != "HS256" {
		return nil, errors.New("unsupported jwt alg")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid jwt payload")
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, err
	}
	if claims.Exp <= time.Now().Unix() {
		return nil, errors.New("jwt expired")
	}
	if claims.Sub <= 0 {
		return nil, errors.New("invalid jwt subject")
	}
	return &claims, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func IssueTokenPair(st *store.Store, u *store.User) (*TokenPair, error) {
	return issueTokenPairWithFamily(st, u, store.RandomToken(16))
}

func issueTokenPairWithFamily(st *store.Store, u *store.User, familyID string) (*TokenPair, error) {
	if st == nil || u == nil {
		return nil, errors.New("store and user are required")
	}
	access, err := SignAccessToken(st.GetJWTSecret(), u, AccessTokenTTL)
	if err != nil {
		return nil, err
	}
	rawRefresh := "rt_" + store.RandomToken(32)
	if err := st.SaveRefreshToken(hashToken(rawRefresh), u.ID, familyID, time.Now().Add(RefreshTokenTTL)); err != nil {
		return nil, err
	}
	return &TokenPair{
		AccessToken:  access,
		RefreshToken: rawRefresh,
		ExpiresIn:    int(AccessTokenTTL.Seconds()),
		TokenType:    "Bearer",
	}, nil
}

func RotateRefreshToken(st *store.Store, rawRefresh string) (*TokenPair, *store.User, error) {
	if st == nil || strings.TrimSpace(rawRefresh) == "" {
		return nil, nil, errors.New("refresh token is required")
	}
	rt, err := st.ConsumeRefreshToken(hashToken(rawRefresh))
	if err != nil {
		return nil, nil, err
	}
	u := st.GetUser(rt.UserID)
	if u == nil || u.Status != store.StatusActive {
		return nil, nil, fmt.Errorf("user is inactive or not found")
	}
	pair, err := issueTokenPairWithFamily(st, u, rt.FamilyID)
	if err != nil {
		return nil, nil, err
	}
	return pair, u, nil
}

func RevokeRefreshToken(st *store.Store, rawRefresh string) {
	if st == nil || strings.TrimSpace(rawRefresh) == "" {
		return
	}
	st.RevokeRefreshToken(hashToken(rawRefresh))
}
