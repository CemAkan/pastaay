package controller

import (
	"io"
	"net/http"
	"strings"
	"testing"

	chaosv1 "github.com/CemAkan/pastaay/operator/api/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestEngineNamespace(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := chaosv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	policy := func(ns string) *chaosv1.ChaosPolicy {
		return &chaosv1.ChaosPolicy{ObjectMeta: metav1.ObjectMeta{Name: "same", Namespace: ns}, Spec: chaosv1.ChaosPolicySpec{Target: ns}}
	}
	r := &ChaosPolicyReconciler{EngineNamespace: "blue", Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(policy("blue"), policy("default")).Build()}
	ctx := t.Context()
	key := types.NamespacedName{Name: "same", Namespace: "default"}
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
		t.Fatal(err)
	}
	var other chaosv1.ChaosPolicy
	if err := r.Get(ctx, key, &other); err != nil || len(other.Finalizers) != 0 {
		t.Fatalf("unexpected finalizers %v, err %v", other.Finalizers, err)
	}
	active, err := r.collectActivePolicies(ctx)
	if err != nil || len(active) != 1 || active[0].Target != "blue" {
		t.Fatalf("active %v, err %v", active, err)
	}
	remaining, err := r.collectActivePoliciesExcluding(ctx, "same")
	if err != nil || len(remaining) != 0 || remaining == nil {
		t.Fatalf("rollback %v, err %v", remaining, err)
	}
}

type engineReply func(*http.Request) (*http.Response, error)

func (f engineReply) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRollbackAcknowledgement(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := chaosv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	key := types.NamespacedName{Namespace: "default", Name: "slow"}
	now := metav1.Now()
	p := &chaosv1.ChaosPolicy{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name, DeletionTimestamp: &now, Finalizers: []string{chaosPolicyFinalizer}}}
	r := &ChaosPolicyReconciler{EngineURL: "http://engine.test/rollback", Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(p).Build()}
	saved := sharedEngineClient
	t.Cleanup(func() { sharedEngineClient = saved })
	status := http.StatusServiceUnavailable
	calls := 0
	sharedEngineClient = &http.Client{Transport: engineReply(func(req *http.Request) (*http.Response, error) {
		calls++
		b, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil || string(b) != `{"policies":[],"version":1}` {
			t.Fatalf("rollback %s: %v", b, err)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	req := ctrl.Request{NamespacedName: key}
	ctx := t.Context()
	if res, err := r.Reconcile(ctx, req); err != nil || res.RequeueAfter <= 0 {
		t.Fatalf("retry %v: %v", res, err)
	}
	var pending chaosv1.ChaosPolicy
	if err := r.Get(ctx, key, &pending); err != nil || len(pending.Finalizers) != 1 || pending.Finalizers[0] != chaosPolicyFinalizer {
		t.Fatalf("pending %v: %v", pending.Finalizers, err)
	}
	status = http.StatusOK
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, key, &pending); !apierrors.IsNotFound(err) || calls != 2 {
		t.Fatalf("after ack: %v, %d posts", err, calls)
	}
}
