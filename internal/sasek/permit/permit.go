// Package permit is the signed order promo-api gives sasek-exec: run exactly
// this payload, once, until this time. sasek-exec trusts nothing else.
package permit

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Permit struct {
	ActionID      int64  `json:"action_id"`
	Revision      int64  `json:"revision"`
	Tool          string `json:"tool"`
	Account       string `json:"account"`
	PayloadSHA256 string `json:"payload_sha256"`
	GrantID       string `json:"grant_id"`
	Exp           int64  `json:"exp"`
}

// Order is the request body for sasek-exec. The signature covers the encoded
// permit bytes, so nothing is re-encoded before the check.
type Order struct {
	Permit    []byte `json:"permit"`
	Signature string `json:"signature"`
	Payload   string `json:"payload"`
}

// Result is what sasek-exec answers. Unknown means the outside world may have
// changed: the caller must ask, never retry.
type Result struct {
	Status string `json:"status"` // done | failed | unknown
	Detail string `json:"detail"`
}

var ErrInvalid = errors.New("permit refused")

func Hash(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func mac(key, msg []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return h.Sum(nil)
}

func Sign(key []byte, p Permit, payload string) (Order, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return Order{}, err
	}
	return Order{Permit: raw, Signature: hex.EncodeToString(mac(key, raw)), Payload: payload}, nil
}

func Verify(key []byte, o Order, now time.Time) (Permit, error) {
	var p Permit
	sig, err := hex.DecodeString(o.Signature)
	if err != nil || !hmac.Equal(sig, mac(key, o.Permit)) {
		return p, fmt.Errorf("%w: signature", ErrInvalid)
	}
	if err := json.Unmarshal(o.Permit, &p); err != nil {
		return p, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if now.Unix() >= p.Exp {
		return p, fmt.Errorf("%w: expired", ErrInvalid)
	}
	if Hash(o.Payload) != p.PayloadSHA256 {
		return p, fmt.Errorf("%w: payload does not match its hash", ErrInvalid)
	}
	if p.ActionID <= 0 || p.Revision <= 0 {
		return p, fmt.Errorf("%w: no action", ErrInvalid)
	}
	return p, nil
}
