/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	chaosv1 "github.com/CemAkan/pastaay/operator/api/v1"
)

var _ = Describe("ChaosPolicy controller", func() {
	It("applies the policy and posts the empty set before deletion", func() {
		ctx := context.Background()
		posts := make(chan []byte, 2)
		engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			posts <- body
			w.WriteHeader(http.StatusOK)
		}))
		defer engine.Close()
		controller := &ChaosPolicyReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), EngineURL: engine.URL}
		p := &chaosv1.ChaosPolicy{
			ObjectMeta: metav1.ObjectMeta{Namespace: "default", GenerateName: "test-resource-"},
			Spec:       chaosv1.ChaosPolicySpec{Type: "http", Target: "/checkout", ErrorChance: 0.5},
		}
		Expect(k8sClient.Create(ctx, p)).To(Succeed())
		key := types.NamespacedName{Namespace: p.Namespace, Name: p.Name}
		reconcileOnce := func() {
			result, err := controller.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(Equal(reconcile.Result{}))
		}
		reconcileOnce()
		Expect(k8sClient.Get(ctx, key, p)).To(Succeed())
		Expect(p.Finalizers).To(ContainElement(chaosPolicyFinalizer))
		Expect(posts).To(BeEmpty())
		reconcileOnce()
		Expect(posts).To(Receive(MatchJSON(`{"version":1,"policies":[{"type":"http","target":"/checkout","errorChance":0.5}]}`)))
		Expect(k8sClient.Get(ctx, key, p)).To(Succeed())
		Expect(p.Status.Phase).To(Equal("Applied"))
		Expect(p.Status.LastAppliedTime).NotTo(BeNil())

		Expect(k8sClient.Delete(ctx, p)).To(Succeed())
		reconcileOnce()
		Expect(posts).To(Receive(MatchJSON(`{"version":1,"policies":[]}`)))
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, key, &chaosv1.ChaosPolicy{}))
		}).Should(BeTrue())
	})
})
