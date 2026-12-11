# What v0.4 shows

These files hold what an installation of v0.4 shows in a fixed order, so that sprint 14.3 (the module
contract) can move code between owners and prove that nothing an installation sees has changed. They
were written by the tests below, run with `-update` on the code of v0.4 (the tree of commit
`8ac1147`, which has no product change since the release), before any file of the product was edited.

**They are never rewritten.** A fixture that stops matching means the code changed behaviour: fix the
code. The only way to rewrite one is to check out the commit that added this directory.

| File | Written by | Content |
|---|---|---|
| `catalogue.json` | `TestCatalogueOfV04` (T-1385), `internal/kernel/authz` | `authz.Catalogue()` and `authz.Roles()`, in order, every field |
| `event-types.txt` | `TestEventTypesOfV04` (T-1386), `internal/kernel/outbox` | the nine event types that have a schema, sorted |
| `declare/platform.yaml`, `declare/tenant.yaml` | `TestDeclareOfV04` (T-1390), `internal/kernel/declare` | the export of a platform and of a tenant that hold an item of every member |
| `declare/plan-{empty,equal,differing,conflicting}-{platform,tenant}.txt` | the same | the lines of the dry run of four plans for each kind |
| `tenant-export/` | `TestTenantExportOfV04` (T-1392), `internal/kernel/tenantexport` | the manifest (its `created_at` is a constant) and the files of an export |
| `move/inventory.txt` | `TestMoveOfV04` (T-1394), `internal/kernel/tenantmove` | the name and class of each table of the move, in import order |
| `move/manifest.json` | the same | the manifest of the bundle of the fixture tenant; times, digests, identifiers, cell and key version names are constants; files, classes, row counts and the ledger of the source are real |
| `migrations.sum` | the `migrations.sum` of the tag `v0.4.0`, taken with `git show` (the directory had another path then) | the ledger of v0.4.0: name and checksum of migrations 0001 to 0020 (T-1397) |
| `erasure-statements.txt` | `TestDeleterWithNoEraser` (the block of T-1393), `internal/kernel/lifecycle` | the statements that a whole deletion sends, as the recording proxy sees them, white space collapsed |

`test/fixtures/vault/v0.4-sealed.json` is the fixture of the vault of sprint 14.2; it is not part of this
directory and is not touched either.

The files hold synthetic names only. No key, token or credential is among them.
