# Security handling

- Candidate security findings (a failing security check, a suspected weakness) go only to the restricted channel of NEX-SEC-AUDIT-001. Never into tracked files, commit messages, pull requests, public reports or pages. Record only that a candidate exists and where it went.
- No real credentials or subscriber data anywhere. Use the secret sentinels (Vault in the program rig, INJ-13) and search output for them.
- Never record passwords, private keys, bearer tokens, full signed media URLs, full SDP or ICE credentials, or Wi-Fi credentials, in evidence or anywhere else.
- Never send the owner's personal details to an outside service.
