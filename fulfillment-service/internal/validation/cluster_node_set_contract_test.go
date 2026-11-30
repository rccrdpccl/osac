// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"buf.build/go/protovalidate"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	privatev1 "github.com/osac-project/osac/proto/gen/osac/private/v1"
	publicv1 "github.com/osac-project/osac/proto/gen/osac/public/v1"
)

var _ = DescribeTable("ClusterNodeSet requires exactly one worker backend", func(input string, valid bool) {
	for _, nodeSet := range []proto.Message{&publicv1.ClusterNodeSet{}, &privatev1.ClusterNodeSet{}} {
		Expect(protojson.Unmarshal([]byte(input), nodeSet)).To(Succeed())
		err := protovalidate.Validate(nodeSet)
		if valid {
			Expect(err).NotTo(HaveOccurred(), "%T", nodeSet)
		} else {
			Expect(err).To(HaveOccurred(), "%T", nodeSet)
		}
	}
},
	Entry("compute only", `{"size":1,"computeInstanceType":{"id":"small"}}`, true),
	Entry("bare metal only", `{"size":1,"baremetalInstanceType":{"id":"standard"}}`, true),
	Entry("neither", `{"size":1}`, false),
	Entry("both", `{"size":1,"computeInstanceType":{"id":"small"},"baremetalInstanceType":{"id":"standard"}}`, false),
)
