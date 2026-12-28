package homeassistant

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWSClientImpl_CreateDashboard_OmitsEmptyIcon(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		icon     string
		wantIcon bool
	}{
		{name: "empty icon omitted", icon: "", wantIcon: false},
		{name: "non-empty icon included", icon: "mdi:home", wantIcon: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotParams map[string]any
			c := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
					if cmdType != "lovelace/dashboards/create" {
						t.Errorf("sent command %q, want %q", cmdType, "lovelace/dashboards/create")
					}
					gotParams = params
					return makeWSResultMsg(DashboardEntry{URLPath: "test"}), nil
				},
			})

			_, err := c.CreateDashboard(context.Background(), DashboardConfig{
				URLPath: "test",
				Title:   "Test",
				Icon:    tt.icon,
			})
			if err != nil {
				t.Fatalf("CreateDashboard returned error: %v", err)
			}

			got, ok := gotParams["icon"]
			if ok != tt.wantIcon {
				t.Errorf("params[%q] present = %v, want %v (got value %v)", "icon", ok, tt.wantIcon, got)
			}
			if tt.wantIcon && got != tt.icon {
				t.Errorf("params[%q] = %v, want %q", "icon", got, tt.icon)
			}
		})
	}
}

func TestWSClientImpl_CreateDashboard_OmitsEmptyOptionalFields(t *testing.T) {
	t.Parallel()

	t.Run("all optional fields unset", func(t *testing.T) {
		t.Parallel()

		var gotParams map[string]any
		c := newWSClientImplWithSender(&mockWSClientSender{
			sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
				if cmdType != "lovelace/dashboards/create" {
					t.Errorf("sent command %q, want %q", cmdType, "lovelace/dashboards/create")
				}
				gotParams = params
				return makeWSResultMsg(DashboardEntry{URLPath: "test"}), nil
			},
		})

		_, err := c.CreateDashboard(context.Background(), DashboardConfig{
			URLPath: "test",
			Title:   "Test",
		})
		if err != nil {
			t.Fatalf("CreateDashboard returned error: %v", err)
		}

		if gotParams["url_path"] != "test" {
			t.Errorf("params[%q] = %v, want %q", "url_path", gotParams["url_path"], "test")
		}
		if gotParams["title"] != "Test" {
			t.Errorf("params[%q] = %v, want %q", "title", gotParams["title"], "Test")
		}
		for _, key := range []string{"mode", "require_admin", "show_in_sidebar", "icon"} {
			if got, ok := gotParams[key]; ok {
				t.Errorf("params[%q] present = %v, want absent", key, got)
			}
		}
	})

	t.Run("all optional fields set", func(t *testing.T) {
		t.Parallel()

		var gotParams map[string]any
		c := newWSClientImplWithSender(&mockWSClientSender{
			sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
				gotParams = params
				return makeWSResultMsg(DashboardEntry{URLPath: "test"}), nil
			},
		})

		requireAdmin := true
		showInSidebar := false
		_, err := c.CreateDashboard(context.Background(), DashboardConfig{
			URLPath:       "test",
			Title:         "Test",
			Mode:          "storage",
			RequireAdmin:  &requireAdmin,
			ShowInSidebar: &showInSidebar,
		})
		if err != nil {
			t.Fatalf("CreateDashboard returned error: %v", err)
		}

		if gotParams["mode"] != "storage" {
			t.Errorf("params[%q] = %v, want %q", "mode", gotParams["mode"], "storage")
		}
		if gotParams["require_admin"] != true {
			t.Errorf("params[%q] = %v, want %v (dereferenced bool, not pointer)", "require_admin", gotParams["require_admin"], true)
		}
		if gotParams["show_in_sidebar"] != false {
			t.Errorf("params[%q] = %v, want %v (dereferenced bool, not pointer)", "show_in_sidebar", gotParams["show_in_sidebar"], false)
		}
	})
}

func TestWSClientImpl_SignPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		path     string
		expires  int
		wantPath string
	}{
		{
			name:     "sign path with expires",
			path:     "/api/camera_proxy/camera.front_door",
			expires:  30,
			wantPath: "/api/camera_proxy/camera.front_door?authSig=abc123",
		},
		{
			name:     "sign path without expires",
			path:     "/api/image/test.jpg",
			expires:  0,
			wantPath: "/api/image/test.jpg?authSig=xyz789",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			impl := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
					if cmdType != "auth/sign_path" {
						t.Errorf("unexpected command: %s", cmdType)
					}
					if params["path"] != tt.path {
						t.Errorf("path mismatch: got %v, want %v", params["path"], tt.path)
					}
					return makeWSResultMsg(map[string]string{"path": tt.wantPath}), nil
				},
			})

			ctx := context.Background()
			signedPath, err := impl.SignPath(ctx, tt.path, tt.expires)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if signedPath != tt.wantPath {
				t.Errorf("got %q, want %q", signedPath, tt.wantPath)
			}
		})
	}
}

func TestWSClientImpl_GetLovelaceConfig(t *testing.T) {
	t.Parallel()

	lovelaceConfig := map[string]any{
		"title": "Home",
		"views": []any{
			map[string]any{"title": "Main", "path": "main"},
		},
	}

	tests := []struct {
		name        string
		urlPath     string
		wantURLPath bool
	}{
		{name: "default dashboard", urlPath: "", wantURLPath: false},
		{name: "named dashboard", urlPath: "lovelace-energy", wantURLPath: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotParams map[string]any
			impl := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
					if cmdType != "lovelace/config" {
						t.Errorf("unexpected command: %s", cmdType)
					}
					gotParams = params
					return makeWSResultMsg(lovelaceConfig), nil
				},
			})

			ctx := context.Background()
			config, err := impl.GetLovelaceConfig(ctx, tt.urlPath)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if config["title"] != "Home" {
				t.Errorf("title mismatch: got %v, want Home", config["title"])
			}

			gotURLPath, ok := gotParams["url_path"]
			if tt.wantURLPath {
				if !ok || gotURLPath != tt.urlPath {
					t.Errorf("params[\"url_path\"] = %v, ok=%v, want %q", gotURLPath, ok, tt.urlPath)
				}
			} else if ok {
				t.Errorf("params[\"url_path\"] = %v, want key absent", gotURLPath)
			}
		})
	}
}

func TestWSClientImpl_BrowseMedia(t *testing.T) {
	t.Parallel()

	browseResult := MediaBrowseResult{
		Title:          "Media",
		MediaClass:     "directory",
		MediaContentID: "media-source://media_source",
		Children: []*MediaBrowseResult{
			{Title: "Music", MediaClass: "directory", MediaContentID: "media-source://media_source/music"},
		},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "media_source/browse_media" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(browseResult), nil
		},
	})

	ctx := context.Background()
	result, err := impl.BrowseMedia(ctx, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Title != "Media" {
		t.Errorf("title mismatch: got %v, want Media", result.Title)
	}

	if len(result.Children) != 1 {
		t.Errorf("got %d children, want 1", len(result.Children))
	}
}

func TestWSClientImpl_GetCameraStream(t *testing.T) {
	t.Parallel()

	streamInfo := StreamInfo{
		URL: "http://192.168.1.100:8123/api/hls/abc123/playlist.m3u8",
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "camera/stream" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["entity_id"] != "camera.front_door" {
				t.Errorf("entity_id mismatch: got %v", params["entity_id"])
			}
			return makeWSResultMsg(streamInfo), nil
		},
	})

	ctx := context.Background()
	info, err := impl.GetCameraStream(ctx, "camera.front_door")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if info.URL != streamInfo.URL {
		t.Errorf("URL mismatch: got %q, want %q", info.URL, streamInfo.URL)
	}
}

func TestWSClientImplWithSender_SignPath(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "auth/sign_path" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["path"] != "/api/test" {
				t.Errorf("path mismatch: %v", params["path"])
			}
			if params["expires"] != 30 {
				t.Errorf("expires mismatch: %v", params["expires"])
			}
			return makeWSResultMsg(map[string]string{"path": "/api/test?sig=abc"}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	path, err := client.SignPath(context.Background(), "/api/test", 30)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if path != "/api/test?sig=abc" {
		t.Errorf("path mismatch: %v", path)
	}
}

func TestWSClientImplWithSender_SignPath_NoExpires(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			if params["expires"] != nil {
				t.Error("expires should not be set")
			}
			return makeWSResultMsg(map[string]string{"path": "/api/test"}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.SignPath(context.Background(), "/api/test", 0)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_GetCameraStream(t *testing.T) {
	t.Parallel()

	streamInfo := StreamInfo{URL: "http://test/stream.m3u8"}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "camera/stream" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["entity_id"] != "camera.test" {
				t.Errorf("entity_id mismatch: %v", params["entity_id"])
			}
			return makeWSResultMsg(streamInfo), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	info, err := client.GetCameraStream(context.Background(), "camera.test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.URL != streamInfo.URL {
		t.Errorf("URL mismatch: %v", info.URL)
	}
}

func TestWSClientImplWithSender_BrowseMedia(t *testing.T) {
	t.Parallel()

	browseResult := MediaBrowseResult{Title: "Media", MediaClass: "directory"}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "media_source/browse_media" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["media_content_id"] != "media-source://test" {
				t.Errorf("media_content_id mismatch: %v", params["media_content_id"])
			}
			return makeWSResultMsg(browseResult), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.BrowseMedia(context.Background(), "media-source://test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Title != "Media" {
		t.Errorf("Title mismatch: %v", result.Title)
	}
}

func TestWSClientImplWithSender_BrowseMedia_EmptyID(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			if params["media_content_id"] != nil {
				t.Error("media_content_id should not be set for empty ID")
			}
			return makeWSResultMsg(MediaBrowseResult{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.BrowseMedia(context.Background(), "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_GetLovelaceConfig(t *testing.T) {
	t.Parallel()

	config := map[string]any{"title": "Home", "views": []any{}}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "lovelace/config" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(config), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetLovelaceConfig(context.Background(), "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["title"] != "Home" {
		t.Errorf("title mismatch: %v", result["title"])
	}
}

func TestWSClientImplWithSender_SignPath_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("sign error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.SignPath(context.Background(), "/api/test", 30)

	if err == nil || !strings.Contains(err.Error(), "sign path failed") {
		t.Errorf("expected sign path failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_SignPath_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.SignPath(context.Background(), "/api/test", 30)

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetCameraStream_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("stream error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetCameraStream(context.Background(), "camera.test")

	if err == nil || !strings.Contains(err.Error(), "get camera stream failed") {
		t.Errorf("expected get camera stream failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetCameraStream_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetCameraStream(context.Background(), "camera.test")

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_BrowseMedia_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("browse error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.BrowseMedia(context.Background(), "")

	if err == nil || !strings.Contains(err.Error(), "browse media failed") {
		t.Errorf("expected browse media failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_BrowseMedia_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.BrowseMedia(context.Background(), "")

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetLovelaceConfig_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("lovelace error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetLovelaceConfig(context.Background(), "")

	if err == nil || !strings.Contains(err.Error(), "get lovelace config failed") {
		t.Errorf("expected get lovelace config failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetLovelaceConfig_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetLovelaceConfig(context.Background(), "")

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}
