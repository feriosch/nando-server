package tests

import (
	"net/http"
	"reflect"
	"testing"
)

func TestTheWebAppReadsMusicsSettingsAndNeedsASession(t *testing.T) {
	_, phone := signedInBrowser(t)
	saved := callTool[settingsJSON](t, phone.tools(), "music_save_settings", map[string]any{
		"learningLimit": 20,
		"tasteProfile":  map[string]any{"text": "Loves anthems everyone can shout along to."},
	})

	if got := get[settingsJSON](phone, "/api/music/settings", http.StatusOK); !reflect.DeepEqual(got, saved) {
		t.Errorf("GET /api/music/settings = %+v; want what the Tools answer, %+v", got, saved)
	}

	stranger := &browser{nando: phone.nando}
	get[struct{}](stranger, "/api/music/settings", http.StatusUnauthorized)
}

func TestTheWebAppNeverWritesMusicsSettings(t *testing.T) {
	_, phone := signedInBrowser(t)

	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodPost} {
		phone.must(method, "/api/music/settings", map[string]any{"learningLimit": 20}, http.StatusMethodNotAllowed)
	}
}
