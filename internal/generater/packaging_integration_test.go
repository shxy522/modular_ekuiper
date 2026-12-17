package generater

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lf-edge/ekuiper/internal/conf"
	"github.com/stretchr/testify/require"
)

func packagingEnvironment(t *testing.T) {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)
	base := t.TempDir()
	etc, err := conf.GetConfLoc()
	require.NoError(t, err)
	config, err := os.ReadFile(filepath.Join(etc, "templates/function/configPython.json"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(base, "etc/templates/function"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "etc/templates/function/configPython.json"), config, 0644))
	t.Setenv(conf.KuiperBaseKey, base)
	require.NoError(t, os.Chdir(base))
	oldConfig := conf.Config
	conf.Config = &conf.KuiperConf{}
	conf.Config.Basic.RestIp = "127.0.0.1"
	conf.Config.Basic.RestPort = 9081
	t.Cleanup(func() {
		conf.Config = oldConfig
		require.NoError(t, os.Chdir(wd))
	})
}

func packageRequest(t *testing.T, source string, dependencies []string) []byte {
	t.Helper()
	data, err := json.Marshal(wrapperMeta{
		PkgName: "edge_phone", Version: "1.0",
		Functions: []*wrapperFunc{{Name: "edge_phone", FilesPath: source, OtherFilePath: dependencies, HasInitModel: true}},
	})
	require.NoError(t, err)
	return data
}

func artifactFiles(t *testing.T, artifact string) map[string]string {
	t.Helper()
	u, err := url.Parse(artifact)
	require.NoError(t, err)
	r, err := zip.OpenReader(strings.TrimPrefix(u.Path, "/"))
	require.NoError(t, err)
	defer r.Close()
	files := make(map[string]string)
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		reader, err := f.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(reader)
		reader.Close()
		require.NoError(t, err)
		files[f.Name] = string(content)
	}
	return files
}

func TestSignedDownloadsProduceCompletePluginZip(t *testing.T) {
	packagingEnvironment(t)
	params := url.Values{}
	params.Set("X-Amz-Credential", strings.Join([]string{"test", "20261206", "us-east-1", "s3", "aws4_request"}, "/"))
	params.Set("X-Amz-Signature", strings.Repeat("a", 300))
	query := params.Encode()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != query {
			http.Error(w, "signature changed", http.StatusForbidden)
			return
		}
		if strings.HasSuffix(r.URL.Path, "edge_phone.py") {
			fmt.Fprint(w, "BASE = '{{.BASEPATH}}'\ndef init_model(): pass\ndef edge_phone(): pass\n")
		} else {
			fmt.Fprintf(w, "# dependency %s", filepath.Base(r.URL.Path))
		}
	}))
	defer server.Close()
	var dependencies []string
	for _, name := range []string{"docker_utils.py", "general_pb2.py", "general_pb2_grpc.py", "connection.py"} {
		dependencies = append(dependencies, server.URL+"/"+name+"?"+query)
	}
	data := packageRequest(t, server.URL+"/edge_phone.py?"+query, dependencies)
	artifact, err := PackageSrcCode(data)
	require.NoError(t, err)
	files := artifactFiles(t, artifact)
	for _, name := range []string{"edge_phone.py", "edge_phone_wrapper.py", "docker_utils.py", "general_pb2.py", "general_pb2_grpc.py", "connection.py", "main.py", "edge_phone.json"} {
		require.Contains(t, files, name)
	}
	for name := range files {
		require.NotContains(t, name, "?")
		require.NotContains(t, name, "X-Amz")
	}
	require.Contains(t, files["edge_phone.py"], "/kuiper/plugins/portable/edge_phone/")
	require.Contains(t, files["edge_phone_wrapper.py"], "from edge_phone import edge_phone")

	// Repeating a successful build must return a new artifact, not overwrite the old URL.
	second, err := PackageSrcCode(data)
	require.NoError(t, err)
	require.NotEqual(t, artifact, second)
	require.Equal(t, files, artifactFiles(t, artifact))
}

func TestFailedDownloadDoesNotReturnOrOverwritePreviousZip(t *testing.T) {
	packagingEnvironment(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.py" {
			http.Error(w, "expired signature", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, "def edge_phone(): pass\n")
	}))
	defer server.Close()
	source := server.URL + "/edge_phone.py?X-Amz-Signature=valid"
	previous, err := PackageSrcCode(packageRequest(t, source, nil))
	require.NoError(t, err)
	previousFiles := artifactFiles(t, previous)
	legacy := "web/common/static/edge_phone.zip"
	require.NoError(t, os.WriteFile(legacy, []byte("legacy ZIP must not be returned"), 0644))
	for _, input := range [][]byte{
		packageRequest(t, source, []string{server.URL + "/missing.py?X-Amz-Signature=expired"}),
		packageRequest(t, server.URL+"/missing.py", nil),
		packageRequest(t, "", nil),
	} {
		artifact, err := PackageSrcCode(input)
		require.Error(t, err)
		require.Empty(t, artifact)
		zips, err := filepath.Glob("web/common/static/*.zip")
		require.NoError(t, err)
		require.Len(t, zips, 2)
		require.Equal(t, previousFiles, artifactFiles(t, previous))
	}
}

func TestConcurrentSameNameBuildsRemainIndependent(t *testing.T) {
	packagingEnvironment(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "# build %s\ndef edge_phone(): pass\n", r.URL.Query().Get("build"))
	}))
	defer server.Close()
	type result struct {
		artifact string
		err      error
		marker   string
	}
	results := make(chan result, 2)
	for _, marker := range []string{"first", "second"} {
		data := packageRequest(t, server.URL+"/edge_phone.py?build="+marker, nil)
		go func(marker string, data []byte) {
			artifact, err := PackageSrcCode(data)
			results <- result{artifact, err, marker}
		}(marker, data)
	}
	urls := make(map[string]bool)
	for i := 0; i < 2; i++ {
		r := <-results
		require.NoError(t, r.err)
		require.False(t, urls[r.artifact])
		urls[r.artifact] = true
		files := artifactFiles(t, r.artifact)
		require.Contains(t, files["edge_phone.py"], "# build "+r.marker)
		require.Contains(t, files, "edge_phone_wrapper.py")
	}
}

func TestZipFailureDoesNotPublishPartialArchive(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "old.zip")
	require.NoError(t, os.WriteFile(destination, []byte("previous artifact"), 0644))
	source := filepath.Join(dir, "source.py")
	require.NoError(t, os.WriteFile(source, []byte("valid source"), 0644))
	require.Error(t, Zip(destination, source, filepath.Join(dir, "missing.py")))
	contents, err := os.ReadFile(destination)
	require.NoError(t, err)
	require.Equal(t, "previous artifact", string(contents))
	temporary, err := filepath.Glob(filepath.Join(dir, ".package-*.tmp"))
	require.NoError(t, err)
	require.Empty(t, temporary)
}
