/*
This file is part of Astarte.

Copyright 2020-26 SECO Mind Srl.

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

package controllerutils

import (
	apiv2alpha1 "github.com/astarte-platform/astarte-kubernetes-operator/api/api/v2alpha1"
	integrationutils "github.com/astarte-platform/astarte-kubernetes-operator/test/integration"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
)

var _ = Describe("controllerutils tests", Ordered, Serial, func() {
	const (
		CustomAstarteName      = "example-astarte"
		CustomAstarteNamespace = "astarte-controllerutils-tests"
	)

	cr := &apiv2alpha1.Astarte{}

	BeforeAll(func() {
		integrationutils.CreateNamespace(k8sClient, CustomAstarteNamespace)
	})

	AfterAll(func() {
		integrationutils.DeleteNamespace(k8sClient, CustomAstarteNamespace)
	})

	BeforeEach(func() {
		cr = baseCr.DeepCopy()
		cr.SetName(CustomAstarteName)
		cr.SetNamespace(CustomAstarteNamespace)
		cr.SetResourceVersion("")
		integrationutils.DeployAstarte(k8sClient, cr)
	})

	AfterEach(func() {
		integrationutils.TeardownResourcesInNamespace(ctx, k8sClient, CustomAstarteNamespace)
	})

	Describe("controllerutils reconciliation tests", func() {
		PIt("reconciles with ReconcileHelper", func() {})

		It("should not let CFSSL use a new CA until the CA bundle is valid", func() {
			bundleSecret := &v1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "my-ca-bundle", Namespace: CustomAstarteNamespace},
				Data:       map[string][]byte{"ca.crt": []byte("invalid")},
			}
			Expect(k8sClient.Create(ctx, bundleSecret)).To(Succeed())
			cr.Spec.CFSSL.CABundleSecret.Name = bundleSecret.Name

			helper := &ReconcileHelper{Client: k8sClient, Scheme: scheme.Scheme}
			cfsslName := types.NamespacedName{Name: CustomAstarteName + "-cfssl", Namespace: CustomAstarteNamespace}

			Expect(helper.ReconcileAstarteResources(cr)).To(MatchError(ContainSubstring("invalid CA bundle")))
			Expect(apierrors.IsNotFound(k8sClient.Get(ctx, cfsslName, &appsv1.Deployment{}))).To(BeTrue())

			bundleSecret.Data["ca.crt"] = integrationutils.CreateCACertificate("CA", "CA")
			Expect(k8sClient.Update(ctx, bundleSecret)).To(Succeed())

			Expect(helper.ReconcileAstarteResources(cr)).To(Succeed())
			Expect(k8sClient.Get(ctx, cfsslName, &appsv1.Deployment{})).To(Succeed())
		})
	})
})
