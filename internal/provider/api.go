package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	miniflux "miniflux.app/v2/client"
)

// apiClient is the official client plus the request it cannot make.
type apiClient struct {
	*miniflux.Client
	endpoint string
	auth     credentials
	http     *http.Client
}

func newAPIClient(endpoint string, auth credentials, httpClient *http.Client) *apiClient {
	return &apiClient{
		Client:   miniflux.NewClientWithOptions(endpoint, auth.option(), miniflux.WithHTTPClient(httpClient)),
		endpoint: strings.TrimSuffix(strings.TrimSuffix(endpoint, "/"), "/v1"),
		auth:     auth,
		http:     httpClient,
	}
}

// credentials hold either an API key or a username and password.
type credentials struct{ apiKey, username, password string }

func (c credentials) option() miniflux.Option {
	if c.apiKey != "" {
		return miniflux.WithAPIKey(c.apiKey)
	}
	return miniflux.WithCredentials(c.username, c.password)
}

// createUser exists because CreateUserContext of the official client leaves out
// the OpenID Connect ID, which the API accepts at creation only.
func (c *apiClient) createUser(ctx context.Context, user *miniflux.UserCreationRequest) (*miniflux.User, error) {
	body, err := json.Marshal(user)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/v1/users", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.auth.apiKey != "" {
		req.Header.Set("X-Auth-Token", c.auth.apiKey)
	} else {
		req.SetBasicAuth(c.auth.username, c.auth.password)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	switch resp.StatusCode {
	case http.StatusCreated:
		var created miniflux.User
		if err := json.Unmarshal(payload, &created); err != nil {
			return nil, fmt.Errorf("miniflux: unexpected response: %w", err)
		}
		return &created, nil
	case http.StatusUnauthorized:
		return nil, miniflux.ErrNotAuthorized
	case http.StatusForbidden:
		return nil, miniflux.ErrForbidden
	case http.StatusNotFound:
		return nil, miniflux.ErrNotFound
	}
	var failure struct {
		Message string `json:"error_message"`
	}
	if json.Unmarshal(payload, &failure) == nil && failure.Message != "" {
		return nil, fmt.Errorf("miniflux: %s", failure.Message)
	}
	return nil, fmt.Errorf("miniflux: status code=%d", resp.StatusCode)
}
