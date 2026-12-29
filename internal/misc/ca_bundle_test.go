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
	"encoding/pem"

	integrationutils "github.com/astarte-platform/astarte-kubernetes-operator/test/integration"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("CA bundle testing", func() {
	var oldRoot, newRoot, intermediate []byte

	BeforeEach(func() {
		oldRoot = integrationutils.CreateCACertificate("Old Root", "Old Root")
		newRoot = integrationutils.CreateCACertificate("New Root", "New Root")
		intermediate = integrationutils.CreateCACertificate("Intermediate", "New Root")
	})

	It("should accept a single root", func() {
		Expect(ValidateCABundle(oldRoot)).To(Succeed())
	})

	It("should accept several roots and intermediates, in any order", func() {
		Expect(ValidateCABundle(bytes.Join([][]byte{oldRoot, intermediate, newRoot}, []byte("\n")))).To(Succeed())
	})

	It("should reject a bundle without certificates", func() {
		Expect(ValidateCABundle(nil)).To(MatchError(ContainSubstring("no certificate")))
		Expect(ValidateCABundle([]byte("not a PEM"))).To(MatchError(ContainSubstring("no certificate")))
	})

	It("should reject a bundle without a self-signed root", func() {
		Expect(ValidateCABundle(intermediate)).To(MatchError(ContainSubstring("no self-signed root CA")))
	})

	It("should reject a bundle holding a private key", func() {
		key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("key")})
		Expect(ValidateCABundle(append(oldRoot, key...))).To(MatchError(ContainSubstring("PRIVATE KEY")))
	})

	It("should reject a certificate which can't be decoded", func() {
		invalid := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid")})
		Expect(ValidateCABundle(append(oldRoot, invalid...))).To(MatchError(ContainSubstring("certificate 2 can't be decoded")))
	})

	It("should reject a truncated entry", func() {
		truncated := append(oldRoot, newRoot[:len(newRoot)/2]...)
		Expect(ValidateCABundle(truncated)).To(MatchError(ContainSubstring("malformed PEM entry")))
	})
})
