package utils

import (
	"context"
	"errors"
	"testing"

	configv2 "github.com/xco-sk/eck-custom-resources/apis/config/v2"
	k8sv1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type getStub struct {
	client.Client
	err error
}

func (g getStub) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return g.err
}

// A caller releases a finalizer on ErrSecretNotFound, so every other reason a lookup
// can fail must stay distinguishable from it.
func TestSecretLookupDistinguishesMissingFromOtherFailures(t *testing.T) {
	secrets := schema.GroupResource{Resource: "secrets"}
	cases := []struct {
		name         string
		err          error
		wantNotFound bool
	}{
		{name: "present"},
		{name: "missing", err: apierrors.NewNotFound(secrets, "creds"), wantNotFound: true},
		{name: "forbidden", err: apierrors.NewForbidden(secrets, "creds", errors.New("rbac denied"))},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cli := getStub{err: c.err}
			var secret k8sv1.Secret
			errs := map[string]error{
				"user":        GetUserSecret(cli, context.Background(), "default", &configv2.UsernamePasswordAuthentication{SecretName: "creds"}, &secret),
				"certificate": GetCertificateSecret(cli, context.Background(), "default", &configv2.PublicCertificate{SecretName: "creds"}, &secret),
			}
			for lookup, err := range errs {
				if (err != nil) != (c.err != nil) {
					t.Errorf("%s: expected error %v, got %v", lookup, c.err, err)
				}
				if got := errors.Is(err, ErrSecretNotFound); got != c.wantNotFound {
					t.Errorf("%s: expected ErrSecretNotFound %v, got %v", lookup, c.wantNotFound, err)
				}
			}
		})
	}
}
