# recordview

This directory contains editable sources. Review the separate deployment and Web patches before installation.

## Fixed contracts

- example.record.list@1.0.0 (query, example_record) is provided by the existing owner.


## Acceptance evidence

- [ ] authorized_success

- [ ] bilingual_labels

- [ ] channel_coverage

- [ ] cross_tenant_denial

- [ ] out_of_scope_denial

- [ ] plugin_contract

- [ ] registered_versions

- [ ] runtime_slots

- [ ] unauthorized_denial

Unauthorized requests, other tenants and inaccessible IDs must return no records and make no changes. For each command check the approved effect exactly once, a stable replay receipt and no event on rollback. Run plugintest.Contract, check-entities, check-capability-coverage and the channel integration tests with an isolated database.
