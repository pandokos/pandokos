# Migrations of llm-gateway

The rules of section 5.12 of the design of sprint 14.3 (ADR 0088):

1. The ledger is one table and one sequence: the number in a file name is the schema version, whichever directory the file is in.
2. The numbers 0001 to 0020 are the shared history in the kernel's directory; a file here is numbered above the kernel's last.
3. Among the files a release adds, the kernel's have the lowest numbers, then each module's in the order of the composition root; a later sprint of the same release may add a kernel file above a module's (sprint 13.4 adds 0026 above 0024 and 0025), and the merged list has no gap.
4. A file here creates, alters and drops only the tables the ownership map gives to llm-gateway; it may reference a kernel table in a foreign key.
5. A file here names no function that names tables of the kernel and of the gateway, and adds no column to a kernel table.
6. The first line is `-- pandokos:compatible-from K`, as everywhere (sprint 8.2).
7. `make migrations-sum` writes `../migrations.sum` once the directory holds a file; it never changes the line of a file that was released.
8. Nothing is added to the kernel's directory for the gateway, and nothing here changes a released file.
