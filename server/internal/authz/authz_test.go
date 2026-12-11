package authz

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"easyeye/internal/db/store"
)

func TestChecker(t *testing.T) {
	rows := []store.UserCameraPermission{{UserID: 2, CameraID: 1, CanLive: 1}, {UserID: 2, CameraID: 3, CanPlayback: 1}}
	var fail bool
	loads := 0
	c := &Checker{log: slog.New(slog.NewTextHandler(io.Discard, nil)), load: func(context.Context) ([]store.UserCameraPermission, error) {
		loads++
		if fail {
			return nil, errors.New("db down")
		}
		return rows, nil
	}}
	admin, kid := store.User{ID: 1, Role: RoleAdmin}, store.User{ID: 2, Role: RoleMember}
	for _, tc := range []struct {
		u    store.User
		a    Action
		cam  int64
		want bool
	}{
		{admin, Playback, 9, true},
		{kid, Live, 1, true}, {kid, Playback, 1, false}, {kid, View, 1, true},
		{kid, Live, 3, false}, {kid, Playback, 3, true}, {kid, View, 3, true},
		{kid, View, 2, false}, {store.User{ID: 5, Role: RoleMember}, View, 1, false},
	} {
		if got := c.Can(tc.u, tc.a, tc.cam); got != tc.want {
			t.Errorf("user %d %s camera %d: %v", tc.u.ID, tc.a, tc.cam, got)
		}
	}
	if loads != 1 {
		t.Fatalf("permissions loaded %d times, want 1 (cached)", loads)
	}
	// 读取失败时一律拒绝，下次重新读取
	c.Invalidate()
	fail = true
	if c.Can(kid, Live, 1) {
		t.Fatal("allowed while permissions could not be loaded")
	}
	fail = false
	if !c.Can(kid, Live, 1) || len(c.Of(kid)) != 2 || c.Of(admin) != nil {
		t.Fatal("after recovery")
	}
}
