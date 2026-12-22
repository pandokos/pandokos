# Migrations of credential-broker

The rules of section 5.12 of the design of sprint 14.3 (ADR 0088):

1. The ledger is one table and one sequence: the number in a file name is the schema version, whichever directory the file is in.
2. A file here is numbered above the kernel's shared history; the merged list of all directories has no gap.
3. A file here creates, alters and drops only the tables the ownership map gives to credential-broker; it may reference a kernel table in a foreign key.
4. A file here names no function that names tables of the kernel and of the module, and adds no column to a kernel table.
5. The first line is `-- pandokos:compatible-from K`, as everywhere (sprint 8.2).
6. `make migrations-sum` writes `../migrations.sum` once the directory holds a file; it never changes the line of a file that was released.
7. Nothing is added to the kernel's directory for the module, and nothing here changes a released file.
