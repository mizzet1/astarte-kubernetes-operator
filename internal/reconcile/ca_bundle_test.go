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

package reconcile

import (
	"go.openly.dev/pointy"

	apiv2alpha1 "github.com/astarte-platform/astarte-kubernetes-operator/api/api/v2alpha1"
	"github.com/astarte-platform/astarte-kubernetes-operator/internal/misc"
	integrationutils "github.com/astarte-platform/astarte-kubernetes-operator/test/integration"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
)

var _ = Describe("CA bundle testing", Ordered, Serial, func() {
	const (
		CustomAstarteName      = "example-astarte"
		CustomAstarteNamespace = "ca-bundle-test"
		UserSecretName         = "my-ca-bundle"
		CopySecretName         = CustomAstarteName + "-cfssl-ca-bundle"
	)

	var cr *apiv2alpha1.Astarte
	var userSecret *v1.Secret
	var oldCA, newCA []byte

	getPairingPodTemplate := func() v1.PodTemplateSpec {
		Expect(EnsureAstarteGenericAPIComponent(cr, cr.Spec.Components.Pairing, apiv2alpha1.Pairing, k8sClient, scheme.Scheme)).To(Succeed())
		deployment := &appsv1.Deployment{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: CustomAstarteName + "-pairing", Namespace: CustomAstarteNamespace}, deployment)).To(Succeed())
		return deployment.Spec.Template
	}

	getVerneMQPodTemplate := func() v1.PodTemplateSpec {
		Expect(EnsureVerneMQ(cr, k8sClient, scheme.Scheme)).To(Succeed())
		statefulSet := &appsv1.StatefulSet{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: GetVerneMQStatefulSetName(cr), Namespace: CustomAstarteNamespace}, statefulSet)).To(Succeed())
		return statefulSet.Spec.Template
	}

	getCopiedBundle := func() []byte {
		secret := &v1.Secret{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: CopySecretName, Namespace: CustomAstarteNamespace}, secret)).To(Succeed())
		return secret.Data[misc.CABundleKey]
	}

	updateBundle := func(bundle []byte) {
		userSecret.Data = map[string][]byte{misc.CABundleKey: bundle}
		Expect(k8sClient.Update(ctx, userSecret)).To(Succeed())
	}

	BeforeAll(func() {
		integrationutils.CreateNamespace(k8sClient, CustomAstarteNamespace)
	})

	AfterAll(func() {
		integrationutils.DeleteNamespace(k8sClient, CustomAstarteNamespace)
	})

	BeforeEach(func() {
		oldCA = integrationutils.CreateCACertificate("Old CA", "Old CA")
		newCA = integrationutils.CreateCACertificate("New CA", "New CA")

		userSecret = &v1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: UserSecretName, Namespace: CustomAstarteNamespace},
			Data:       map[string][]byte{misc.CABundleKey: oldCA},
		}
		Expect(k8sClient.Create(ctx, userSecret)).To(Succeed())

		cr = baseCr.DeepCopy()
		cr.SetName(CustomAstarteName)
		cr.SetNamespace(CustomAstarteNamespace)
		cr.SetResourceVersion("")
		cr.Spec.VerneMQ.SSLListener = pointy.Bool(true)
		cr.Spec.VerneMQ.SSLListenerCertSecretName = "broker-cert"
		cr.Spec.CFSSL.CABundleSecret.Name = UserSecretName
		integrationutils.DeployAstarte(k8sClient, cr)
	})

	AfterEach(func() {
		integrationutils.TeardownResourcesInNamespace(ctx, k8sClient, CustomAstarteNamespace)
	})

	It("should leave Pairing and VerneMQ untouched when there is no bundle", func() {
		cr.Spec.CFSSL.CABundleSecret.Name = ""
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())

		pairing := getPairingPodTemplate()
		Expect(pairing.Annotations).To(BeEmpty())
		Expect(pairing.Spec.Containers[0].Env).ToNot(ContainElement(HaveField("Name", "PAIRING_CA_CERT")))

		vernemq := getVerneMQPodTemplate()
		Expect(vernemq.Spec.Containers[0].Env).ToNot(ContainElement(HaveField("Name", "VERNEMQ_CA_BUNDLE_FILE")))
		Expect(vernemq.Spec.Volumes).ToNot(ContainElement(HaveField("Name", caBundleVolumeName)))
	})

	It("should pass the same bundle to Pairing and VerneMQ", func() {
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())
		Expect(getCopiedBundle()).To(Equal(oldCA))

		Expect(getPairingPodTemplate().Spec.Containers[0].Env).To(ContainElement(v1.EnvVar{
			Name: "PAIRING_CA_CERT",
			ValueFrom: &v1.EnvVarSource{SecretKeyRef: &v1.SecretKeySelector{
				LocalObjectReference: v1.LocalObjectReference{Name: CopySecretName},
				Key:                  "ca.crt",
			}},
		}))

		vernemq := getVerneMQPodTemplate()
		Expect(vernemq.Spec.Containers[0].Env).To(ContainElement(v1.EnvVar{
			Name:  "VERNEMQ_CA_BUNDLE_FILE",
			Value: "/devices-ca-bundle/ca.crt",
		}))
		// With a subPath, changes would never reach the Pod
		Expect(vernemq.Spec.Containers[0].VolumeMounts).To(ContainElement(v1.VolumeMount{
			Name:      caBundleVolumeName,
			MountPath: "/devices-ca-bundle",
			ReadOnly:  true,
		}))
		Expect(vernemq.Spec.Volumes).To(ContainElement(And(
			HaveField("Name", caBundleVolumeName),
			HaveField("VolumeSource.Secret.SecretName", CopySecretName),
		)))
	})

	It("should restart Pairing, but not VerneMQ, when the bundle changes", func() {
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())
		pairing := getPairingPodTemplate()
		vernemq := getVerneMQPodTemplate()

		// Nothing changes until the bundle does
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())
		Expect(getPairingPodTemplate()).To(Equal(pairing))

		bundle := append(append([]byte{}, oldCA...), newCA...)
		updateBundle(bundle)
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())

		Expect(getCopiedBundle()).To(Equal(bundle))
		Expect(getPairingPodTemplate().Annotations[caBundleChecksumAnnotation]).
			ToNot(Equal(pairing.Annotations[caBundleChecksumAnnotation]))
		Expect(getVerneMQPodTemplate()).To(Equal(vernemq))
	})

	It("should keep the last valid bundle when the new one is invalid", func() {
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())
		pairing := getPairingPodTemplate()

		updateBundle([]byte("invalid"))
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(MatchError(ContainSubstring(UserSecretName)))

		Expect(getCopiedBundle()).To(Equal(oldCA))
		Expect(getPairingPodTemplate()).To(Equal(pairing))
	})

	It("should fail when the Secret doesn't exist", func() {
		cr.Spec.CFSSL.CABundleSecret.Name = "missing"
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).ToNot(Succeed())
	})

	It("should not mount the bundle when VerneMQ doesn't terminate TLS", func() {
		cr.Spec.VerneMQ.SSLListener = pointy.Bool(false)
		Expect(EnsureCABundle(cr, k8sClient, scheme.Scheme)).To(Succeed())

		vernemq := getVerneMQPodTemplate()
		Expect(vernemq.Spec.Containers[0].Env).ToNot(ContainElement(HaveField("Name", "VERNEMQ_CA_BUNDLE_FILE")))
		Expect(vernemq.Spec.Volumes).ToNot(ContainElement(HaveField("Name", caBundleVolumeName)))
	})
})
