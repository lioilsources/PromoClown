package permit

import (
	"errors"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	key := []byte("test key")
	now := time.Unix(1_800_000_000, 0)
	good := Permit{ActionID: 41, Revision: 2, Tool: "ifttt.fire", PayloadSHA256: Hash("payload"), Exp: now.Unix() + 60}
	order := func(p Permit, payload string) Order {
		o, err := Sign(key, p, payload)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if p, err := Verify(key, order(good, "payload"), now); err != nil || p != good {
		t.Fatalf("valid order: %+v, %v", p, err)
	}
	tampered := order(good, "payload")
	tampered.Permit = []byte(string(tampered.Permit[:len(tampered.Permit)-1]) + " }")
	noAction := good
	noAction.ActionID = 0
	for name, tc := range map[string]struct {
		o   Order
		key string
		at  time.Time
	}{
		"other payload": {order(good, "payload!"), "test key", now},
		"other key":     {order(good, "payload"), "test kez", now},
		"expired":       {order(good, "payload"), "test key", now.Add(time.Minute)},
		"tampered":      {tampered, "test key", now},
		"no action":     {order(noAction, "payload"), "test key", now},
		"empty":         {Order{}, "test key", now},
	} {
		if _, err := Verify([]byte(tc.key), tc.o, tc.at); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
