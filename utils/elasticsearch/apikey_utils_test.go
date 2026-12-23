package elasticsearch

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	configv2 "github.com/xco-sk/eck-custom-resources/apis/config/v2"
	"github.com/xco-sk/eck-custom-resources/apis/es.eck/v1alpha1"
	k8sv1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	fullApikeyBody = `{"name":"my-key","expiration":"30d","role_descriptors":{},"metadata":{"team":"a"}}`
	invalidatedOk  = `{"invalidated_api_keys":["key-id"],"previously_invalidated_api_keys":[],"error_count":0}`
	byId           = `{"ids":["key-id"]}`
	byName         = `{"name":"my-key","owner":true}`
)

// secretStore holds at most one secret; any other call panics on the nil embedded client.
type secretStore struct {
	client.Client
	secret    *k8sv1.Secret
	getErr    error
	createErr error
}

func (s *secretStore) Get(_ context.Context, key client.ObjectKey, o client.Object, _ ...client.GetOption) error {
	if s.getErr != nil {
		return s.getErr
	}
	if s.secret == nil {
		return apierrors.NewNotFound(schema.GroupResource{Resource: "secrets"}, key.Name)
	}
	s.secret.DeepCopyInto(o.(*k8sv1.Secret))
	return nil
}

func (s *secretStore) Create(_ context.Context, o client.Object, _ ...client.CreateOption) error {
	if s.createErr != nil {
		return s.createErr
	}
	s.secret = o.(*k8sv1.Secret).DeepCopy()
	return nil
}

func (s *secretStore) Delete(_ context.Context, o client.Object, _ ...client.DeleteOption) error {
	if s.secret == nil {
		return apierrors.NewNotFound(schema.GroupResource{Resource: "secrets"}, o.GetName())
	}
	s.secret = nil
	return nil
}

func apikeySecret(value string) *k8sv1.Secret {
	return &k8sv1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-resource", Namespace: "default"},
		Data:       map[string][]byte{"apikey": []byte(value)},
	}
}

func TestDeleteApikey(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("key-id:key-secret"))

	cases := []struct {
		name        string
		secret      *k8sv1.Secret
		specBody    string
		status      int
		response    string
		wantRequest string
		wantErr     bool
	}{
		{name: "invalidates by the id in the secret", secret: apikeySecret(encoded), specBody: fullApikeyBody, status: 200, response: invalidatedOk, wantRequest: byId},
		{name: "id does not need a readable spec body", secret: apikeySecret(encoded), specBody: `{`, status: 200, response: invalidatedOk, wantRequest: byId},
		{name: "missing secret falls back to own keys by name", specBody: fullApikeyBody, status: 200, response: invalidatedOk, wantRequest: byName},
		{name: "secret without an id falls back to own keys by name", secret: apikeySecret("not base64"), specBody: fullApikeyBody, status: 200, response: invalidatedOk, wantRequest: byName},
		{name: "key already gone", secret: apikeySecret(encoded), specBody: fullApikeyBody, status: 404, response: `{}`, wantRequest: byId},
		{name: "rejected request keeps the secret", secret: apikeySecret(encoded), specBody: fullApikeyBody, status: 403, response: `{}`, wantRequest: byId, wantErr: true},
		{name: "errors reported with 200 keep the secret", secret: apikeySecret(encoded), specBody: fullApikeyBody, status: 200, response: `{"error_count":1,"error_details":[{"type":"exception"}]}`, wantRequest: byId, wantErr: true},
		{name: "no secret and no name means no key was created", specBody: `{}`},
		{name: "no secret and unreadable spec body means no key was created", specBody: `{`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotRequest string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/_security/api_key" {
					t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
				}
				body, _ := io.ReadAll(r.Body)
				gotRequest = string(body)
				w.Header().Set("X-Elastic-Product", "Elasticsearch")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.response)
			}))
			defer server.Close()

			esClient, err := GetElasticsearchClient(nil, context.Background(), configv2.ElasticsearchSpec{Url: server.URL}, ctrl.Request{})
			if err != nil {
				t.Fatal(err)
			}
			cli := &secretStore{secret: c.secret}

			req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "default", Name: "my-resource"}}
			apikey := v1alpha1.ElasticsearchApikey{Spec: v1alpha1.ElasticsearchApikeySpec{Body: c.specBody}}
			_, err = DeleteApikey(cli, context.Background(), esClient, apikey, req)

			if (err != nil) != c.wantErr {
				t.Fatalf("wantErr %v, got %v", c.wantErr, err)
			}
			if gotRequest != c.wantRequest {
				t.Errorf("expected request %q, got %q", c.wantRequest, gotRequest)
			}

			getErr := cli.Get(context.Background(), req.NamespacedName, &k8sv1.Secret{})
			wantSecret := c.secret != nil && c.wantErr
			if wantSecret && getErr != nil {
				t.Errorf("secret must be kept for the retry, got %v", getErr)
			}
			if !wantSecret && !apierrors.IsNotFound(getErr) {
				t.Errorf("secret must be gone, got %v", getErr)
			}
		})
	}
}

// Falling back to the name on any failed lookup could invalidate the wrong key.
func TestDeleteApikeySecretLookupFailure(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()
	esClient, err := GetElasticsearchClient(nil, context.Background(), configv2.ElasticsearchSpec{Url: server.URL}, ctrl.Request{})
	if err != nil {
		t.Fatal(err)
	}
	cli := &secretStore{getErr: apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "my-resource", errors.New("rbac denied"))}

	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "default", Name: "my-resource"}}
	apikey := v1alpha1.ElasticsearchApikey{Spec: v1alpha1.ElasticsearchApikeySpec{Body: fullApikeyBody}}
	if _, err := DeleteApikey(cli, context.Background(), esClient, apikey, req); !apierrors.IsForbidden(err) {
		t.Fatalf("expected the lookup error, got %v", err)
	}
	if called {
		t.Error("Elasticsearch must not be called when the secret lookup fails")
	}
}

func TestCreateApikey(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("key-id:key-secret"))
	secretsDenied := apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "my-resource", errors.New("rbac denied"))

	cases := []struct {
		name       string
		secret     *k8sv1.Secret
		createErr  error
		wantCalls  []string
		wantSecret string
		wantErr    bool
	}{
		{name: "creates the key and the secret", wantCalls: []string{"PUT " + fullApikeyBody}, wantSecret: encoded},
		{name: "existing key is not created again", secret: apikeySecret(encoded), wantSecret: encoded},
		{name: "foreign secret blocks creation", secret: apikeySecret("something else"), wantSecret: "something else", wantErr: true},
		{name: "key is invalidated when the secret cannot be stored", createErr: secretsDenied, wantCalls: []string{"PUT " + fullApikeyBody, "DELETE " + byId}, wantErr: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				calls = append(calls, r.Method+" "+string(body))
				w.Header().Set("X-Elastic-Product", "Elasticsearch")
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodDelete {
					_, _ = io.WriteString(w, invalidatedOk)
					return
				}
				_, _ = io.WriteString(w, `{"id":"key-id","name":"my-key","api_key":"key-secret","encoded":"`+encoded+`"}`)
			}))
			defer server.Close()
			esClient, err := GetElasticsearchClient(nil, context.Background(), configv2.ElasticsearchSpec{Url: server.URL}, ctrl.Request{})
			if err != nil {
				t.Fatal(err)
			}

			cli := &secretStore{secret: c.secret, createErr: c.createErr}

			req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "default", Name: "my-resource"}}
			apikey := v1alpha1.ElasticsearchApikey{Spec: v1alpha1.ElasticsearchApikeySpec{Body: fullApikeyBody}}
			_, err = CreateApikey(cli, context.Background(), esClient, apikey, req)

			if (err != nil) != c.wantErr {
				t.Fatalf("wantErr %v, got %v", c.wantErr, err)
			}
			if !slices.Equal(calls, c.wantCalls) {
				t.Errorf("expected calls %q, got %q", c.wantCalls, calls)
			}
			var secret k8sv1.Secret
			if err := cli.Get(context.Background(), req.NamespacedName, &secret); client.IgnoreNotFound(err) != nil {
				t.Fatal(err)
			}
			if got := string(secret.Data["apikey"]); got != c.wantSecret {
				t.Errorf("expected secret value %q, got %q", c.wantSecret, got)
			}
		})
	}
}
