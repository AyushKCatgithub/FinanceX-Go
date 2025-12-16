package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var phone = regexp.MustCompile(`^\+?[0-9]{10,15}$`)

// A valid dummy hash keeps unknown-user login cost comparable to wrong-password login.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("unusable-dummy-password"), bcrypt.DefaultCost)

func (s *Server) register(c *gin.Context) {
	var in struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		FullName    string `json:"fullName"`
		PhoneNumber string `json:"phoneNumber"`
	}
	if !bind(c, &in) {
		return
	}
	in.Username = strings.ToLower(clean(in.Username))
	in.FullName = clean(in.FullName)
	addr, err := mail.ParseAddress(in.Username)
	if err != nil || addr.Address != in.Username || len(in.Username) > 254 || len(in.Password) < 12 || len(in.Password) > 72 || len(in.FullName) < 1 || len(in.FullName) > 120 || !phone.MatchString(in.PhoneNumber) {
		fail(c, 400, "valid email, fullName, phoneNumber and password of 12–72 bytes required")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		fail(c, 500, "password processing failed")
		return
	}
	user := User{Username: in.Username, Password: string(hash), FullName: in.FullName, PhoneNumber: in.PhoneNumber, Role: "ROLE_USER"}
	if err = s.db(c).Create(&user).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(201, gin.H{"id": user.ID, "username": user.Username})
}
func (s *Server) login(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	if len(in.Password) > 72 || len(in.Username) > 254 {
		fail(c, 401, "invalid credentials")
		return
	}
	var user User
	result := s.db(c).Where("username = ?", strings.ToLower(clean(in.Username))).Take(&user)
	hash := []byte(user.Password)
	if result.Error != nil {
		hash = dummyHash
	}
	err := bcrypt.CompareHashAndPassword(hash, []byte(in.Password))
	if result.Error != nil || err != nil {
		fail(c, 401, "invalid credentials")
		return
	}
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: strconv.FormatInt(user.ID, 10), Issuer: "financex", Audience: jwt.ClaimStrings{"financex-api"}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))})
	signed, err := token.SignedString([]byte(s.Config.JWTSecret))
	if err != nil {
		fail(c, 500, "token issuance failed")
		return
	}
	c.JSON(200, gin.H{"token": signed, "userId": user.ID, "expiresIn": 3600})
}
func (s *Server) authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := strings.Fields(c.GetHeader("Authorization"))
		if len(h) != 2 || !strings.EqualFold(h[0], "Bearer") {
			fail(c, 401, "bearer token required")
			return
		}
		claims := &jwt.RegisteredClaims{}
		_, err := jwt.ParseWithClaims(h[1], claims, func(token *jwt.Token) (any, error) { return []byte(s.Config.JWTSecret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("financex"), jwt.WithAudience("financex-api"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
		id, e := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || e != nil || id < 1 {
			fail(c, 401, "invalid or expired token")
			return
		}
		var user User
		if err = s.db(c).Select("id", "username", "role").First(&user, id).Error; err != nil {
			fail(c, 401, "invalid token user")
			return
		}
		c.Set("user", user)
		c.Next()
	}
}
func (s *Server) authorize() gin.HandlerFunc {
	return func(c *gin.Context) {
		allowed, err := s.Policy.Enforce(c.MustGet("user").(User).Role, c.Request.URL.Path, c.Request.Method)
		if err != nil || !allowed {
			fail(c, 403, "access denied")
			return
		}
		c.Next()
	}
}
func (s *Server) metricsAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.Config.MetricsToken == "" {
			fail(c, 503, "metrics token not configured")
			return
		}
		got := sha256.Sum256([]byte(c.GetHeader("Authorization")))
		want := sha256.Sum256([]byte("Bearer " + s.Config.MetricsToken))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			fail(c, 401, "metrics authentication required")
			return
		}
		c.Next()
	}
}
func (s *Server) stats(c *gin.Context) {
	var users, transactions int64
	if err := s.db(c).Model(&User{}).Count(&users).Error; err != nil {
		dbError(c, err)
		return
	}
	if err := s.db(c).Model(&Transaction{}).Count(&transactions).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(200, gin.H{"users": users, "transactions": transactions})
}
