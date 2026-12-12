package commander

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrInspectionUnavailable = errors.New("Commander identity inspection unavailable")
var ErrIdentityMappingUnsupported = errors.New("Commander does not document a verified subject mapping")

type InspectedManagerToken struct {
	ManagerID string
	UserID    string
	Username  string
}

// ManagerTokenInspector calls the approved Commander manager API. SubjectIsUserID
// must only be enabled after the target Commander version establishes the same
// subject namespace as signed extension user.id.
type ManagerTokenInspector struct {
	APIURL          string
	ManagerID       string
	SubjectIsUserID bool
	Client          *http.Client
}

func (i *ManagerTokenInspector) InspectManagerToken(ctx context.Context, bearer string) (InspectedManagerToken, error) {
	base, err := url.Parse(i.APIURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	if strings.TrimSpace(bearer) == "" || len(bearer) > 8192 || i.ManagerID == "" {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/auth/inspect"
	body, _ := json.Marshal(struct {
		Token string `json:"token"`
	}{bearer})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.String(), bytes.NewReader(body))
	if err != nil {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	client := i.Client
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return InspectedManagerToken{}, ErrInvalidManagerToken
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	dataRaw, err := io.ReadAll(io.LimitReader(resp.Body, (16<<10)+1))
	if err != nil || len(dataRaw) > 16<<10 {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	var data struct {
		ManagerID string          `json:"manager_id"`
		Subject   string          `json:"subject"`
		Username  string          `json:"username"`
		Email     string          `json:"email"`
		Role      string          `json:"role"`
		IssuedAt  json.RawMessage `json:"issued_at"`
		ExpiresAt json.RawMessage `json:"expires_at"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		return InspectedManagerToken{}, ErrInspectionUnavailable
	}
	if data.ManagerID != i.ManagerID {
		return InspectedManagerToken{}, ErrInvalidManagerToken
	}
	if !i.SubjectIsUserID || strings.TrimSpace(data.Subject) == "" {
		return InspectedManagerToken{}, ErrIdentityMappingUnsupported
	}
	return InspectedManagerToken{ManagerID: data.ManagerID, UserID: data.Subject, Username: data.Username}, nil
}

var ErrInvalidManagerToken = errors.New("invalid Commander manager token")

func ValidateInspectionURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("invalid approved Commander API URL")
	}
	if port := u.Port(); port != "" {
		n, parseErr := strconv.Atoi(port)
		if parseErr != nil || n < 1 || n > 65535 {
			return fmt.Errorf("invalid approved Commander API URL")
		}
	}
	return nil
}
