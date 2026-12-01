package satelliteexec

import (
	"context"
	"testing"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

func clusterWithSecret(namespace, name string, data map[string][]byte) *fake.Clientset {
	return fake.NewSimpleClientset(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Data:       data,
	})
}

func k8sToken(key string) map[string]secretref.TokenRef {
	return map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {
			Backend: "cluster", BackendType: "kubernetes", BackendKey: key,
			SecretName: "DB_PASSWORD", Scope: "application",
		},
	}
}

func TestKubernetesResolver_ReadsTheNamedKey(t *testing.T) {
	client := clusterWithSecret("deploys", "app-credentials", map[string][]byte{
		"password": []byte("hunter2"),
		"username": []byte("app"),
	})
	resolver := NewKubernetesResolver(client)

	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		k8sToken("deploys/app-credentials/password"))
	require.NoError(t, err)

	assert.Equal(t, map[string]string{"__LB_SECRET_0000000000000001__": "hunter2"}, values)
}

func TestKubernetesResolver_ReportsWhatIsMissing(t *testing.T) {
	client := clusterWithSecret("deploys", "app-credentials", map[string][]byte{"password": []byte("hunter2")})
	resolver := NewKubernetesResolver(client)

	cases := []struct {
		name  string
		key   string
		wants string
	}{
		{name: "no such secret", key: "deploys/absent/password", wants: "absent"},
		{name: "no such namespace", key: "elsewhere/app-credentials/password", wants: "elsewhere"},
		{name: "no such key in the secret", key: "deploys/app-credentials/nope", wants: "nope"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, k8sToken(tc.key))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "DB_PASSWORD", "the message names the secret")
			assert.Contains(t, err.Error(), tc.wants, "and what was not found")
		})
	}
}

func TestKubernetesResolver_RejectsAMalformedKey(t *testing.T) {
	resolver := NewKubernetesResolver(clusterWithSecret("deploys", "app", nil))

	for _, key := range []string{"", "name", "ns/name", "ns/name/key/extra", "/name/key", "ns//key", "ns/name/"} {
		t.Run(key, func(t *testing.T) {
			_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, k8sToken(key))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "namespace/name/key")
		})
	}
}

func TestKubernetesResolver_ReadsSeveralSecretsAtOnce(t *testing.T) {
	client := clusterWithSecret("deploys", "app-credentials", map[string][]byte{"password": []byte("hunter2")})
	_, err := client.CoreV1().Secrets("other").Create(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: "other", Name: "registry"},
		Data:       map[string][]byte{"token": []byte("tok-abc")},
	}, metav1.CreateOptions{})
	require.NoError(t, err)

	resolver := NewKubernetesResolver(client)
	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, map[string]secretref.TokenRef{
		"__LB_SECRET_0000000000000001__": {BackendType: "kubernetes", BackendKey: "deploys/app-credentials/password", SecretName: "A"},
		"__LB_SECRET_0000000000000002__": {BackendType: "kubernetes", BackendKey: "other/registry/token", SecretName: "B"},
	})
	require.NoError(t, err)

	assert.Equal(t, map[string]string{
		"__LB_SECRET_0000000000000001__": "hunter2",
		"__LB_SECRET_0000000000000002__": "tok-abc",
	}, values)
}

func TestKubernetesResolver_AnEmptyValueIsStillAValue(t *testing.T) {
	client := clusterWithSecret("deploys", "app-credentials", map[string][]byte{"password": {}})
	resolver := NewKubernetesResolver(client)

	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
		k8sToken("deploys/app-credentials/password"))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"__LB_SECRET_0000000000000001__": ""}, values,
		"an empty value is what the cluster holds, not a missing key")
}

func TestLazyKubernetesResolver_OpensOnlyWhenNeeded(t *testing.T) {
	opened := 0
	client := clusterWithSecret("deploys", "app-credentials", map[string][]byte{"password": []byte("hunter2")})
	resolver := NewLazyKubernetesResolver(func() (kubernetes.Interface, error) {
		opened++
		return client, nil
	})

	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, nil)
	require.NoError(t, err)
	assert.Empty(t, values)
	assert.Zero(t, opened, "a satellite with no cluster secret to read needs no cluster")

	for i := 0; i < 3; i++ {
		values, err = resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{},
			k8sToken("deploys/app-credentials/password"))
		require.NoError(t, err)
		assert.Equal(t, "hunter2", values["__LB_SECRET_0000000000000001__"])
	}
	assert.Equal(t, 1, opened, "the client is built once and kept")
}

func TestLazyKubernetesResolver_AFailedOpenIsRetried(t *testing.T) {
	attempts := 0
	client := clusterWithSecret("deploys", "app-credentials", map[string][]byte{"password": []byte("hunter2")})
	resolver := NewLazyKubernetesResolver(func() (kubernetes.Interface, error) {
		attempts++
		if attempts == 1 {
			return nil, assert.AnError
		}
		return client, nil
	})

	_, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, k8sToken("deploys/app-credentials/password"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot reach a Kubernetes cluster")

	values, err := resolver.ResolveTokens(context.Background(), &satellitemsg.ExecuteJobMessage{}, k8sToken("deploys/app-credentials/password"))
	require.NoError(t, err)
	assert.Equal(t, "hunter2", values["__LB_SECRET_0000000000000001__"], "a transient failure does not poison the satellite")
}
