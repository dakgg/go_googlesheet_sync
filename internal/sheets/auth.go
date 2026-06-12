// Package sheets provides a shared Google Sheets client used by the
// csvsync and gentbl commands.
package sheets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"cloud.google.com/go/auth/credentials"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

// NewClient builds a Sheets service from either a service-account or an
// OAuth2 (installed app) credentials file. tokenDir points at the stored
// token (file or a directory in the C# Google.Apis format).
func NewClient(ctx context.Context, credFile, tokenDir string) (*sheets.Service, error) {
	data, err := os.ReadFile(credFile)
	if err != nil {
		return nil, fmt.Errorf("read credentials file %q: %w", credFile, err)
	}

	// Service account JSON has "type": "service_account". OAuth2 client
	// credentials need the interactive user flow below instead, so we dispatch
	// on the credential type explicitly. DetectDefault + WithAuthCredentials is
	// the current (non-deprecated) path through cloud.google.com/go/auth.
	if credentialType(data) == "service_account" {
		creds, err := credentials.DetectDefault(&credentials.DetectOptions{
			CredentialsJSON: data,
			Scopes:          []string{sheets.SpreadsheetsReadonlyScope},
		})
		if err != nil {
			return nil, fmt.Errorf("service account credentials: %w", err)
		}
		return sheets.NewService(ctx, option.WithAuthCredentials(creds))
	}

	oauthCfg, err := google.ConfigFromJSON(data, sheets.SpreadsheetsReadonlyScope)
	if err != nil {
		return nil, fmt.Errorf("parse credentials: %w", err)
	}
	httpClient, err := oauthClient(ctx, oauthCfg, tokenDir)
	if err != nil {
		return nil, err
	}
	return sheets.NewService(ctx, option.WithHTTPClient(httpClient))
}

func credentialType(data []byte) string {
	var v struct {
		Type string `json:"type"`
	}
	json.Unmarshal(data, &v)
	return v.Type
}

func oauthClient(ctx context.Context, cfg *oauth2.Config, tokenDir string) (*http.Client, error) {
	tok, err := loadToken(tokenDir)
	if err != nil {
		tok, err = authorizeInteractive(ctx, cfg)
		if err != nil {
			return nil, err
		}
		saveToken(tokenDir, tok)
	}
	return cfg.Client(ctx, tok), nil
}

// goapisToken matches the C# Google.Apis.Auth token file format.
type goapisToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	IssuedUtc    string `json:"IssuedUtc"`
	ExpiresIn    int    `json:"expires_in"`
}

// loadToken supports a plain Go oauth2.Token file or a directory holding a
// Google.Apis.Auth (C#) token file.
func loadToken(path string) (*oauth2.Token, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, fmt.Errorf("read token dir: %w", err)
		}
		if len(entries) == 0 {
			return nil, fmt.Errorf("token dir %q is empty", path)
		}
		data, err := os.ReadFile(filepath.Join(path, entries[0].Name()))
		if err != nil {
			return nil, err
		}

		var ct goapisToken
		if err := json.Unmarshal(data, &ct); err != nil {
			return nil, fmt.Errorf("parse C# token: %w", err)
		}
		expiry := time.Time{} // zero → oauth2 refreshes using refresh_token
		if ct.IssuedUtc != "" && ct.ExpiresIn > 0 {
			if issued, err := time.Parse(time.RFC3339Nano, ct.IssuedUtc); err == nil {
				expiry = issued.Add(time.Duration(ct.ExpiresIn) * time.Second)
			}
		}
		return &oauth2.Token{
			AccessToken:  ct.AccessToken,
			RefreshToken: ct.RefreshToken,
			TokenType:    ct.TokenType,
			Expiry:       expiry,
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var t oauth2.Token
	return &t, json.Unmarshal(data, &t)
}

func authorizeInteractive(ctx context.Context, cfg *oauth2.Config) (*oauth2.Token, error) {
	cfg.RedirectURL = "urn:ietf:wg:oauth:2.0:oob"
	url := cfg.AuthCodeURL("state-token", oauth2.AccessTypeOffline)
	fmt.Printf("Open this URL in your browser:\n\n  %s\n\nEnter auth code: ", url)
	var code string
	if _, err := fmt.Scan(&code); err != nil {
		return nil, fmt.Errorf("read auth code: %w", err)
	}
	return cfg.Exchange(ctx, code)
}

func saveToken(path string, tok *oauth2.Token) {
	data, _ := json.Marshal(tok)
	_ = os.WriteFile(path, data, 0600)
}
