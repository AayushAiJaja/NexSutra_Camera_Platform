# Post-run Docker resource readback

Captured after runner exit for Compose project `camodm76b25fe02552`. Exact project-label queries returned no rows for containers (`docker ps -a`), networks (`docker network ls`) or volumes (`docker volume ls`). This verifies that no task-labeled Docker resources remained at readback time.

The runner cleanup receipt additionally reports `containers_removed=true`, `networks_removed=true`, `credentials_and_certificates_removed=true`, and `published_ports=false`. It reports `agents_stopped_before_teardown=false` and `agent_logs_secret_scan_clear=false`; resource removal does not replace these missing attestations.
