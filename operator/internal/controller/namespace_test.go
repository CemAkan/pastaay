package controller

import (
	chaosv1 "github.com/CemAkan/pastaay/operator/api/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"testing"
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
