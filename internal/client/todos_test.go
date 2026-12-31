package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/damnedmaker/any-sdd/internal/client"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func TestTodoRefusalsKeepTheirReason(t *testing.T) {
	for _, want := range []error{sdd.ErrTodoAgent, sdd.ErrTodoPerson} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": want.Error()})
		}))
		t.Cleanup(ts.Close)
		c, err := client.New(ts.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.TickTodo(context.Background(), sdd.Principal{}, 1, ""); !errors.Is(err, want) {
			t.Errorf("err = %v, want %v", err, want)
		}
	}
}
