package elasticsearch

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	configv2 "github.com/xco-sk/eck-custom-resources/apis/config/v2"
	"github.com/xco-sk/eck-custom-resources/apis/es.eck/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
)

func TestUpdateIndex(t *testing.T) {
	const (
		settingsCall = `/my-index/_settings {"number_of_replicas":2,"refresh_interval":null}`
		mappingsCall = `/my-index/_mapping {"properties":{"a":{"type":"text"}}}`
	)
	cases := []struct {
		name      string
		body      string
		wantCalls []string
		wantErr   bool
	}{
		{"settings and mappings", `{"settings":{"number_of_shards":1,"number_of_replicas":2},"mappings":{"properties":{"a":{"type":"text"}}}}`, []string{settingsCall, mappingsCall}, false},
		{"settings only", `{"settings":{"number_of_replicas":2}}`, []string{settingsCall}, false},
		{"mappings only", `{"mappings":{"properties":{"a":{"type":"text"}}}}`, []string{mappingsCall}, false},
		{"neither", `{"aliases":{"my-alias":{}}}`, nil, false},
		{"settings of a wrong type", `{"settings":"x"}`, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Elastic-Product", "Elasticsearch")
				w.Header().Set("Content-Type", "application/json")
				body, _ := io.ReadAll(r.Body)
				calls = append(calls, r.URL.Path+" "+string(body))
				_, _ = io.WriteString(w, `{"acknowledged":true}`)
			}))
			defer server.Close()

			esClient, err := GetElasticsearchClient(nil, context.Background(), configv2.ElasticsearchSpec{Url: server.URL}, ctrl.Request{})
			if err != nil {
				t.Fatal(err)
			}
			index := v1alpha1.Index{ObjectMeta: metav1.ObjectMeta{Name: "my-index"}, Spec: v1alpha1.IndexSpec{Body: tc.body}}

			_, err = UpdateIndex(esClient, index, record.NewFakeRecorder(2))
			if (err != nil) != tc.wantErr {
				t.Fatalf("wantErr %v, got %v", tc.wantErr, err)
			}
			if !slices.Equal(calls, tc.wantCalls) {
				t.Errorf("expected calls %q, got %q", tc.wantCalls, calls)
			}
		})
	}
}
