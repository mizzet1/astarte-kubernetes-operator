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

package misc

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"

	apiv2alpha1 "github.com/astarte-platform/astarte-kubernetes-operator/api/api/v2alpha1"
)

// CABundleKey is the key holding the PEM bundle in a CA bundle Secret
const CABundleKey = "ca.crt"

var pemBeginMarker = []byte("-----BEGIN ")

// GetCABundleSecretName returns the name of the Secret holding the validated copy of the devices CA bundle
func GetCABundleSecretName(cr *apiv2alpha1.Astarte) string {
	return cr.Name + "-cfssl-ca-bundle"
}

// ValidateCABundle checks that Astarte can load the given PEM bundle: it must hold only
// certificates, and at least one of them must be a self-signed root CA.
func ValidateCABundle(bundle []byte) error {
	blocks := 0
	hasRoot := false

	for block, rest := pem.Decode(bundle); block != nil; block, rest = pem.Decode(rest) {
		blocks++

		if block.Type != "CERTIFICATE" {
			return fmt.Errorf("it holds a %s PEM entry, only certificates are allowed", block.Type)
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("certificate %d can't be decoded: %w", blocks, err)
		}

		if bytes.Equal(cert.RawSubject, cert.RawIssuer) {
			hasRoot = true
		}
	}

	// pem.Decode silently skips malformed entries
	if blocks != bytes.Count(bundle, pemBeginMarker) {
		return errors.New("it holds a malformed PEM entry")
	}
	if blocks == 0 {
		return errors.New("it holds no certificate")
	}
	if !hasRoot {
		return errors.New("it holds no self-signed root CA")
	}

	return nil
}
