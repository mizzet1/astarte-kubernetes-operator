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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	apiv2alpha1 "github.com/astarte-platform/astarte-kubernetes-operator/api/api/v2alpha1"
	"github.com/astarte-platform/astarte-kubernetes-operator/internal/misc"
)

const (
	caBundleChecksumAnnotation string = "checksum/ca-bundle"
	caBundleVolumeName         string = "devices-ca-bundle"
	caBundleMountPath          string = "/devices-ca-bundle"
)

// EnsureCABundle validates the devices CA bundle provided by the user and copies it to the Secret
// used by Pairing and VerneMQ. An invalid bundle is never copied, so that Pods which are restarted
// in the meantime still find the last valid one.
func EnsureCABundle(cr *apiv2alpha1.Astarte, c client.Client, scheme *runtime.Scheme) error {
	if !hasCABundle(cr) {
		return nil
	}

	secretName := cr.Spec.CFSSL.CABundleSecret.Name
	secret := &v1.Secret{}
	if err := c.Get(context.TODO(), types.NamespacedName{Name: secretName, Namespace: cr.Namespace}, secret); err != nil {
		return err
	}

	bundle := secret.Data[misc.CABundleKey]
	if err := misc.ValidateCABundle(bundle); err != nil {
		return fmt.Errorf("invalid CA bundle in key %s of Secret %s: %w", misc.CABundleKey, secretName, err)
	}

	_, err := misc.ReconcileSecret(misc.GetCABundleSecretName(cr), map[string][]byte{misc.CABundleKey: bundle}, cr, c, scheme, log)
	return err
}

func hasCABundle(cr *apiv2alpha1.Astarte) bool {
	return cr.Spec.CFSSL.CABundleSecret.Name != ""
}

// getCABundleAnnotations returns the annotations restarting a Pod when the CA bundle changes, if there is one.
func getCABundleAnnotations(cr *apiv2alpha1.Astarte, c client.Client) (map[string]string, error) {
	if !hasCABundle(cr) {
		return nil, nil
	}

	secret := &v1.Secret{}
	if err := c.Get(context.TODO(), types.NamespacedName{Name: misc.GetCABundleSecretName(cr), Namespace: cr.Namespace}, secret); err != nil {
		return nil, err
	}

	checksum := sha256.Sum256(secret.Data[misc.CABundleKey])
	return map[string]string{caBundleChecksumAnnotation: hex.EncodeToString(checksum[:])}, nil
}
