package mtx

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthorizer(t *testing.T) {
	a := NewAuthorizer()
	server := a.Issue()
	child := a.Issue(Grant{ActionRead, "cam_1_main_src"}, Grant{ActionPublish, "cam_1_main"})

	cases := []struct {
		name string
		req  AuthRequest
		want bool
	}{
		{"anonymous", AuthRequest{Action: ActionRead, Path: "cam_1_main"}, false},
		{"server any action", AuthRequest{User: server.User, Password: server.Pass, Action: ActionAPI}, true},
		{"server wrong pass", AuthRequest{User: server.User, Password: "x", Action: ActionRead}, false},
		{"child granted read", AuthRequest{User: child.User, Password: child.Pass, Action: ActionRead, Path: "cam_1_main_src"}, true},
		{"child granted publish", AuthRequest{User: child.User, Password: child.Pass, Action: ActionPublish, Path: "cam_1_main"}, true},
		{"child other path", AuthRequest{User: child.User, Password: child.Pass, Action: ActionRead, Path: "cam_2_main"}, false},
		{"child no api", AuthRequest{User: child.User, Password: child.Pass, Action: ActionAPI}, false},
	}
	for _, c := range cases {
		if got := a.Allowed(c.req); got != c.want {
			t.Errorf("%s: allowed=%v, want %v", c.name, got, c.want)
		}
	}

	a.Revoke(child)
	if a.Allowed(AuthRequest{User: child.User, Password: child.Pass, Action: ActionRead, Path: "cam_1_main_src"}) {
		t.Error("revoked credential still allowed")
	}
}

func TestAuthorizerHTTP(t *testing.T) {
	a := NewAuthorizer()
	c := a.Issue()
	post := func(r AuthRequest) int {
		body, _ := json.Marshal(r)
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)))
		return rec.Code
	}
	if code := post(AuthRequest{Action: ActionRead, Path: "p"}); code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", code)
	}
	if code := post(AuthRequest{User: c.User, Password: c.Pass, Action: ActionRead, Path: "p"}); code != http.StatusOK {
		t.Errorf("valid: %d", code)
	}
}
