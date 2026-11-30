# SP2-14 qualification invocation

`go test ./...` and `go test -race ./...` exercise the full ordinary checkout, without external qualification inputs. All 11 roots needing externally admitted SP2-14 inputs are compiled only with the `drwa_qualification` tag. Their original test bodies, assertions and pre-case/oracle checks are unchanged; the tag is a run-mechanism split, not a test skip.

The historical fixture manifest identifies the exact prior node, VM-common and proxy Git commits, VM module/library and workspace checksums. Obtain these read-only inputs separately in sibling directories named `node`, `common`, and `proxy`, with their Git objects and clean working trees. The committed fixture uses relative directory names, path-free workspace templates, committed sum templates, and a source hash calculated from the explicitly selected simulator Git commit, not its mutable worktree. The runner resolves the relative checkout layout to absolute source paths only in the temporary Go workspaces, because the existing compiled CLI identity assertion requires the exact absolute paths in Go build metadata. No machine-specific path is committed. This historical fixture is **not** the final selected source or independently admitted oracle.

Run in an isolated local namespace after resolving the pinned modules into the local cache and selecting Go 1.26.11:

```sh
unshare --user --map-current-user --net -- python3 qualification/sp214/run.py \
  --fixtures ../fixtures --simulator-commit "$(git rev-parse HEAD)" \
  --results ../sp214-qualification-results
```

The runner verifies every input before executing eight existing historical metadata and local fixture roots, in normal and race modes. It retains raw events, workspace inputs, graph identities and a status record with exact root/subtest totals. Absent inputs return exit 77 and **NOT RUN**; mismatched inputs, failed assertions, skipped roots and incomplete output return nonzero **FAIL**. A pass requires all eight roots and all child events to pass in both modes. CI uses the same runner and does not convert a missing-input result into a successful qualification job.

The three FINAL-1 cases (selected runtime configuration, compiled CLI configuration binding and native factory live-state assembly) remain explicit **NOT RUN** in every historical qualification record. They retain their original oracle/input checks, and this runner neither synthesizes the oracle nor starts native assembly. Admission of the final tuple and its independent case oracle remain separate obligations.

The hosted pre-offline dependency step also prepares the exact historical
workspace module graph and compile-time package dependencies using
`prepare_cache.py`. It executes no qualification or test and retains separate
preparation receipts. The qualification runner still requires an isolated
loopback-only network namespace and validates its own independently rendered
workspace locks before any selected historical check.

Online resolver-added checksums stay in disposable preparation workspaces.
Existing committed checksum entries are checked unchanged; the helper then
re-renders the original sealed workspaces separately, disables module and
sum database lookups and requires those original workspaces to remain byte
identical. Only the unchanged pre-offline preparation success is carried to
the historical runner; no generated checksum is adopted.
