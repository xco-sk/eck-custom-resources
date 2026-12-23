package elasticsearch

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	configv2 "github.com/xco-sk/eck-custom-resources/apis/config/v2"
	ctrl "sigs.k8s.io/controller-runtime"
)

func TestDeleteReportsRejectedRequests(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "deleted", status: http.StatusOK},
		{name: "already gone is not an error", status: http.StatusNotFound},
		{name: "forbidden", status: http.StatusForbidden, wantErr: true},
		{name: "server error", status: http.StatusInternalServerError, wantErr: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Elastic-Product", "Elasticsearch")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, "{}")
			}))
			defer server.Close()
			esClient, err := GetElasticsearchClient(nil, context.Background(), configv2.ElasticsearchSpec{Url: server.URL}, ctrl.Request{})
			if err != nil {
				t.Fatal(err)
			}

			deletes := map[string]func(string) (ctrl.Result, error){
				"component template":        func(n string) (ctrl.Result, error) { return DeleteComponentTemplate(esClient, n) },
				"index":                     func(n string) (ctrl.Result, error) { return DeleteIndex(esClient, n) },
				"index lifecycle policy":    func(n string) (ctrl.Result, error) { return DeleteIndexLifecyclePolicy(esClient, n) },
				"index template":            func(n string) (ctrl.Result, error) { return DeleteIndexTemplate(esClient, n) },
				"ingest pipeline":           func(n string) (ctrl.Result, error) { return DeleteIngestPipeline(esClient, n) },
				"role":                      func(n string) (ctrl.Result, error) { return DeleteRole(esClient, n) },
				"snapshot lifecycle policy": func(n string) (ctrl.Result, error) { return DeleteSnapshotLifecyclePolicy(esClient, n) },
				"snapshot repository":       func(n string) (ctrl.Result, error) { return DeleteSnapshotRepository(esClient, n) },
				"user":                      func(n string) (ctrl.Result, error) { return DeleteUser(esClient, n) },
			}
			for resource, del := range deletes {
				if result, err := del("name"); (err != nil) != c.wantErr || result.Requeue != c.wantErr {
					t.Errorf("%s: wantErr %v, got %v (requeue %v)", resource, c.wantErr, err, result.Requeue)
				}
			}
		})
	}
}
