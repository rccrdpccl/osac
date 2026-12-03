// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package migrations

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/onsi/ginkgo/v2/dsl/core"
	. "github.com/onsi/gomega"
)

var _ = DescribeMigration("Attribute compute workers", func() {
	It("accepts only a live local owner, fixes attribution and retains the cluster until the VM is gone", func(ctx context.Context) {
		Expect(tool.Migrate(ctx, 160)).To(Succeed())
		exec := func(sql string) error {
			_, err := conn.Exec(ctx, sql)
			return err
		}
		expectCode := func(sql, code string) {
			GinkgoHelper()
			var pgErr *pgconn.PgError
			Expect(errors.As(exec(sql), &pgErr)).To(BeTrue())
			Expect(pgErr.Code).To(Equal(code))
		}

		const createVM = `insert into compute_instances (id, name, tenant, data)
			values ('vm', 'vm', 'system', '{"status":{"cluster":{"id":"c"},"node_set":"workers"}}')`
		expectCode(createVM, "Z0005")
		Expect(exec(`insert into clusters (id, name, tenant, data) values ('c', 'c', 'system', '{}')`)).To(Succeed())
		Expect(exec(`insert into tenants (id, name, tenant, creator, data)
			values ('other', 'other', 'other', 'system', '{}')`)).To(Succeed())
		expectCode(`insert into compute_instances (id, name, tenant, data) values
			('foreign-worker', 'foreign-worker', 'other', '{"status":{"cluster":{"id":"c"}}}')`, "Z0005")
		Expect(exec(createVM)).To(Succeed())
		expectCode(`update compute_instances set data = data #- '{status,node_set}' where id = 'vm'`, "Z0005")
		expectCode(`update compute_instances set data = data #- '{status,cluster}' where id = 'vm'`, "Z0005")
		expectCode(`delete from clusters where id = 'c'`, "Z0003")
		Expect(exec(`delete from compute_instances where id = 'vm'`)).To(Succeed())
		Expect(exec(`delete from clusters where id = 'c'`)).To(Succeed())
	})
})
