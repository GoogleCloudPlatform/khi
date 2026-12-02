// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package uploadurl issues short-lived URLs that accept a file for one file form field in a single PUT request.
// Clients that cannot run the chunked upload protocol of the Web UI, such as AI agents using curl, use these URLs.
package uploadurl

import (
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

// DefaultTTL is how long an issued upload URL accepts uploads.
const DefaultTTL = 30 * time.Minute

var (
	// ErrUnknownURL indicates that an upload URL token was never issued or has already been claimed.
	ErrUnknownURL = errors.New("unknown upload URL")
	// ErrExpiredURL indicates that an upload URL token was used at or after its expiration time.
	ErrExpiredURL = errors.New("upload URL has expired")
)

// Grant describes an issued upload URL.
type Grant struct {
	// URL is the address that accepts the file body with a PUT request.
	URL string
	// FieldID is the ID of the file form field that receives the file.
	FieldID string
	// MaxSizeBytes is the largest file size the URL accepts.
	MaxSizeBytes int64
	// ExpiresAt is the time at or after which the URL rejects uploads.
	ExpiresAt time.Time
}

// Issuer issues upload URLs and claims the URL tokens in them.
// Each URL is bound to the upload token of one file form field.
type Issuer struct {
	baseURL      string
	maxSizeBytes int64
	ttl          time.Duration

	mu                sync.Mutex
	targetsByURLToken map[string]grantTarget
}

// grantTarget is what claim returns for an issued URL token.
type grantTarget struct {
	uploadTokenID string
	fieldID       string
	expiresAt     time.Time
}

// NewIssuer returns an Issuer whose URLs are baseURL followed by a random URL token.
// baseURL must end with the path that routes to Handler, including the trailing slash.
func NewIssuer(baseURL string, maxSizeBytes int64, ttl time.Duration) *Issuer {
	return &Issuer{
		baseURL:           baseURL,
		maxSizeBytes:      maxSizeBytes,
		ttl:               ttl,
		targetsByURLToken: make(map[string]grantTarget),
	}
}

// Issue returns a new upload URL that stores the file for the upload token uploadTokenID of the file form field fieldID.
func (i *Issuer) Issue(uploadTokenID, fieldID string) Grant {
	urlToken := rand.Text()

	i.mu.Lock()
	defer i.mu.Unlock()
	now := time.Now()
	expiresAt := now.Add(i.ttl)
	// Expired URL tokens can never be used again, so dropping them here keeps the map from growing with every issued URL.
	for issuedURLToken, target := range i.targetsByURLToken {
		if !now.Before(target.expiresAt) {
			delete(i.targetsByURLToken, issuedURLToken)
		}
	}
	i.targetsByURLToken[urlToken] = grantTarget{
		uploadTokenID: uploadTokenID,
		fieldID:       fieldID,
		expiresAt:     expiresAt,
	}

	return Grant{
		URL:          i.baseURL + urlToken,
		FieldID:      fieldID,
		MaxSizeBytes: i.maxSizeBytes,
		ExpiresAt:    expiresAt,
	}
}

// claim returns the target of urlToken and removes urlToken so that its URL accepts no further uploads.
// It returns ErrUnknownURL when urlToken was never issued or was already claimed, and ErrExpiredURL when urlToken has expired.
func (i *Issuer) claim(urlToken string) (grantTarget, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	target, found := i.targetsByURLToken[urlToken]
	if !found {
		return grantTarget{}, ErrUnknownURL
	}
	delete(i.targetsByURLToken, urlToken)
	if !time.Now().Before(target.expiresAt) {
		return grantTarget{}, ErrExpiredURL
	}
	return target, nil
}
