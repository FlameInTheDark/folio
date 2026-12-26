package wopi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrDisabled = errors.New("office editor is not configured")

var supportedExtensions = []string{"docx", "xlsx", "pptx", "odt", "ods", "odp"}

type Config struct {
	EditorInternalURL string
	EditorPublicURL   string
	BaseURL           string
	TokenSecret       string
	TokenTTL          time.Duration
	PublicURL         string
}

func (c Config) Enabled() bool {
	return strings.TrimSpace(c.EditorInternalURL) != "" &&
		strings.TrimSpace(c.EditorPublicURL) != "" &&
		strings.TrimSpace(c.BaseURL) != "" &&
		strings.TrimSpace(c.TokenSecret) != ""
}

func SupportedExtensions() []string {
	return append([]string(nil), supportedExtensions...)
}

func IsSupportedExtension(ext string) bool {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	for _, candidate := range supportedExtensions {
		if candidate == ext {
			return true
		}
	}
	return false
}

type Claims struct {
	UserID  int64  `json:"u"`
	NodeID  int64  `json:"n"`
	Mode    string `json:"m"`
	Expires int64  `json:"e"`
}

type Service struct {
	cfg Config

	mu        sync.Mutex
	actions   map[string]string
	fetchedAt time.Time
}

func NewService(cfg Config) *Service {
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = time.Hour
	}
	return &Service{cfg: cfg}
}

func (s *Service) Config() Config {
	if s == nil {
		return Config{}
	}
	return s.cfg
}

func (s *Service) Enabled() bool {
	return s != nil && s.cfg.Enabled()
}

func (s *Service) EditorOrigin() string {
	return originOf(s.cfg.EditorPublicURL)
}

func (s *Service) PublicOrigin() string {
	return originOf(s.cfg.PublicURL)
}

func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

type discoveryDocument struct {
	NetZones []struct {
		Apps []struct {
			Actions []struct {
				Ext    string `xml:"ext,attr"`
				Name   string `xml:"name,attr"`
				URLSrc string `xml:"urlsrc,attr"`
			} `xml:"action"`
		} `xml:"app"`
	} `xml:"net-zone"`
}

func (s *Service) refreshDiscovery(ctx context.Context) error {
	if s == nil || !s.Enabled() {
		return ErrDisabled
	}
	endpoint := strings.TrimRight(s.cfg.EditorInternalURL, "/") + "/hosting/discovery"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errors.New("editor discovery returned an unexpected status")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	var doc discoveryDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return err
	}
	actions := make(map[string]string)
	for _, zone := range doc.NetZones {
		for _, app := range zone.Apps {
			for _, action := range app.Actions {
				ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(action.Ext), "."))
				mode := strings.ToLower(strings.TrimSpace(action.Name))
				rawURL := strings.TrimSpace(action.URLSrc)
				if ext == "" || mode == "" || rawURL == "" || !IsSupportedExtension(ext) {
					continue
				}
				actions[ext+"|"+mode] = rawURL
			}
		}
	}
	if len(actions) == 0 {
		return errors.New("editor discovery contained no supported actions")
	}
	s.mu.Lock()
	s.actions = actions
	s.fetchedAt = time.Now()
	s.mu.Unlock()
	return nil
}

func (s *Service) ensureDiscovery(ctx context.Context) (map[string]string, error) {
	if s == nil || !s.Enabled() {
		return nil, ErrDisabled
	}
	s.mu.Lock()
	if s.actions != nil && time.Since(s.fetchedAt) < 5*time.Minute {
		actions := s.actions
		s.mu.Unlock()
		return actions, nil
	}
	actions := s.actions
	s.mu.Unlock()
	if err := s.refreshDiscovery(ctx); err != nil {
		if actions != nil {
			return actions, nil
		}
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.actions, nil
}

func (s *Service) OpenTarget(ctx context.Context, ext, mode string, nodeID int64) (string, error) {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "view" && mode != "edit" {
		return "", errors.New("invalid editor mode")
	}
	if !IsSupportedExtension(ext) {
		return "", errors.New("unsupported office document type")
	}
	actions, err := s.ensureDiscovery(ctx)
	if err != nil {
		return "", err
	}
	raw := actions[ext+"|"+mode]
	if raw == "" && mode == "view" {
		raw = actions[ext+"|edit"]
	}
	if raw == "" {
		return "", errors.New("editor action is unavailable for this document type")
	}
	raw = strings.ReplaceAll(raw, "{WOPISrc}", "")
	actionURL, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	publicURL, err := url.Parse(s.cfg.EditorPublicURL)
	if err != nil || publicURL.Scheme == "" || publicURL.Host == "" {
		return "", errors.New("invalid public editor url")
	}
	actionURL.Scheme = publicURL.Scheme
	actionURL.Host = publicURL.Host
	if publicURL.Path != "" && publicURL.Path != "/" {
		actionURL.Path = strings.TrimRight(publicURL.Path, "/") + "/" + strings.TrimLeft(actionURL.Path, "/")
	}
	wopiSrc := strings.TrimRight(s.cfg.BaseURL, "/") + "/wopi/files/" + formatID(nodeID)
	query := actionURL.Query()
	query.Set("WOPISrc", wopiSrc)
	actionURL.RawQuery = query.Encode()
	return actionURL.String(), nil
}

func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func (s *Service) GenerateToken(userID, nodeID int64, mode string) (string, int64, error) {
	if s == nil || !s.Enabled() {
		return "", 0, ErrDisabled
	}
	expires := time.Now().Add(s.cfg.TokenTTL)
	claims := Claims{UserID: userID, NodeID: nodeID, Mode: mode, Expires: expires.Unix()}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", 0, err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(s.cfg.TokenSecret))
	_, _ = mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + signature, expires.UnixMilli(), nil
}

func (s *Service) ValidateToken(token string, nodeID int64) (Claims, error) {
	if s == nil || !s.Enabled() {
		return Claims{}, ErrDisabled
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return Claims{}, errors.New("invalid access token")
	}
	mac := hmac.New(sha256.New, []byte(s.cfg.TokenSecret))
	_, _ = mac.Write([]byte(parts[0]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
		return Claims{}, errors.New("invalid access token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, errors.New("invalid access token")
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, errors.New("invalid access token")
	}
	if claims.Expires <= time.Now().Unix() {
		return Claims{}, errors.New("access token expired")
	}
	if claims.NodeID != nodeID {
		return Claims{}, errors.New("invalid access token")
	}
	if claims.Mode != "view" && claims.Mode != "edit" {
		return Claims{}, errors.New("invalid access token")
	}
	if claims.UserID <= 0 {
		return Claims{}, errors.New("invalid access token")
	}
	return claims, nil
}
