package satelliteexec

import (
	"context"
	"fmt"
	"sync"

	"launchbay/internal/satellitemsg"
	"launchbay/internal/secretref"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// KubernetesResolver reads values from Kubernetes Secrets in the cluster the
// satellite runs in. The control plane never sees these values: a Kubernetes
// backend is decentralized by nature, and the pull endpoint refuses it. See
// adr/secrets/satellite-side-resolution.md.
//
// Which namespaces are readable is the cluster's decision, not Launchbay's.
// The satellite's service account carries exactly the RBAC an operator granted it,
// and a read it is not allowed fails like any other missing secret.
type KubernetesResolver struct {
	client kubernetes.Interface
}

// NewKubernetesResolver returns a resolver over a Kubernetes client.
func NewKubernetesResolver(client kubernetes.Interface) *KubernetesResolver {
	return &KubernetesResolver{client: client}
}

// ResolveTokens implements TokenResolver.
func (r *KubernetesResolver) ResolveTokens(ctx context.Context, _ *satellitemsg.ExecuteJobMessage, tokens map[string]secretref.TokenRef) (map[string]string, error) {
	values := make(map[string]string, len(tokens))

	for token, ref := range tokens {
		namespace, name, field, err := secretref.SplitKubernetesKey(ref.BackendKey)
		if err != nil {
			return nil, ref.WrapError(err)
		}

		secret, err := r.client.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, ref.WrapError(fmt.Errorf("could not read Secret %q in namespace %q: %w", name, namespace, err))
		}

		value, ok := secret.Data[field]
		if !ok {
			return nil, ref.WrapError(fmt.Errorf("Secret %q in namespace %q has no key %q", name, namespace, field))
		}
		values[token] = string(value)
	}

	return values, nil
}

// lazyKubernetesResolver builds its client on first use and keeps it once it
// succeeds, so a satellite that never references a cluster secret never needs
// cluster access, and one transient failure does not poison the rest.
type lazyKubernetesResolver struct {
	open func() (kubernetes.Interface, error)

	mu     sync.Mutex
	client kubernetes.Interface
}

// NewLazyKubernetesResolver returns a resolver that opens its client on demand.
func NewLazyKubernetesResolver(open func() (kubernetes.Interface, error)) TokenResolver {
	return &lazyKubernetesResolver{open: open}
}

func (l *lazyKubernetesResolver) ResolveTokens(ctx context.Context, job *satellitemsg.ExecuteJobMessage, tokens map[string]secretref.TokenRef) (map[string]string, error) {
	if len(tokens) == 0 {
		return nil, nil
	}

	l.mu.Lock()
	if l.client == nil {
		client, err := l.open()
		if err != nil {
			l.mu.Unlock()
			return nil, fmt.Errorf("this satellite cannot reach a Kubernetes cluster to read secrets: %w", err)
		}
		l.client = client
	}
	client := l.client
	l.mu.Unlock()

	return NewKubernetesResolver(client).ResolveTokens(ctx, job, tokens)
}
