# Independent public expected-data contract (FINAL-1)

This is a consumer contract, not an admitted oracle, test result, or new
authority to execute a case. The existing oracle-file digest and pre-case
source, workspace, native module and fixture checks remain mandatory. An
independent competent reviewer supplies the expected values from the exact
selected source and case inputs; the producer must not derive the expected
values by reading that case's observed output.

The JSON object consumed by the two public configuration cases has schema
`sp214-public-config-oracle-v1`. It identifies the exact
`simulator_commit`, `simulator_source_hash1`, `node_commit`,
`common_commit` and `proxy_commit` (simulator dependency source, not a
native deployment's unrelated proxy identity). Only the case being run
needs its corresponding payload; the native live-state case is not admitted
or modified by this contract.

- `selected_node_config`: U06-6's expected configuration.
- `compiled_cli_config.acquisition`: U06-7's original compiled
  acquisition expected data, separate from its in-process effective
  configuration. Contains `node_tree_hash1`, `proxy_tree_hash1` (Go
  Hash1 with empty prefix over independently selected relative files),
  `node_file_count`, `proxy_file_count`,
  `main_config_sha256` and `override_config_sha256`.
- `compiled_cli_config.in_process`: U06-7's separately expected
  effective configuration.

Each expected configuration contains `group_digests`, `gas_relative_file`
and `gas_sha256`. The six group names are `Hasher`, `Marshalizer`
(including size-check delta), `VMExecution`, `VMQuerying`,
`VMGasConfig` (all fields of each public native typed object), and
`General` (only the named `ChainID` and `StartInEpochEnabled` fields).
Each digest is lower-case SHA-256 of canonical JSON: object keys sorted,
no insignificant whitespace, exact integer representation, and the
complete array or object for the group. The native typed JSON field names
are retained; no field may be silently omitted from an expected group.
Gas identity includes the selected relative member and the SHA-256 of its
actual selected file, not merely a nonempty filename. The owning loader
returns a directory-joined path; the comparator checks that actual path
against the selected directory and expected relative member before hashing.

The ordinary comparator test uses only inert in-memory public-shaped
values and tiny text files with independently calculated golden digests. It
is not an executable FINAL-1 oracle or a selected fixture.
