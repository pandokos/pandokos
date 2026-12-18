# Moving a tenant between cells

The command `tenant-move` was replaced by `pandokos organization-move`: a tenant moves with its organization, and every
command of the former tool answers with that sentence and exit code 2. The procedure, the five commands and what
moves are in the [organization move guide](organization-move.md); the cells are in the [cells guide](cells.md).

The `v0.4` tool wrote bundles of format `pandokos-tenant-move`. `organization-move` refuses one by name: export the
organization again.
