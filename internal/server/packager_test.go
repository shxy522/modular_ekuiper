package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSourceCodeHandlerFailureNeverReturnsOldZip(t *testing.T) {
	// Use the real packager and a failed signed dependency download, with an old ZIP present.
	legacy := filepath.Join("web/common/static", "failed_download_regression.zip")
	require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0755))
	require.NoError(t, os.WriteFile(legacy, []byte("old ZIP"), 0644))
	t.Cleanup(func() { os.Remove(legacy) })
	download := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/predict.py" {
			fmt.Fprint(w, "def predict(): pass\n")
			return
		}
		http.Error(w, "signature expired", http.StatusForbidden)
	}))
	defer download.Close()
	body, err := json.Marshal(map[string]interface{}{
		"packagename": "failed_download_regression",
		"functions": []map[string]interface{}{{
			"name": "predict", "filesPath": download.URL + "/predict.py?X-Amz-Signature=valid",
			"otherFilePath": []string{download.URL + "/general_pb2_grpc.py?X-Amz-Signature=expired"},
		}},
	})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	SourceCodeHandler(w, httptest.NewRequest(http.MethodPost, "/packager/python", bytes.NewReader(body)))
	require.Equal(t, http.StatusInternalServerError, w.Code)
	require.Contains(t, w.Body.String(), "package python failed")
	require.NotContains(t, w.Body.String(), "web/common/static/")
	require.NotContains(t, w.Body.String(), ".zip")
	old, err := os.ReadFile(legacy)
	require.NoError(t, err)
	require.Equal(t, "old ZIP", string(old))
}
