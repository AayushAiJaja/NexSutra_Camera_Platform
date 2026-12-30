# Physical D-Link demo launcher

This launcher starts and stops the Mac Compose stack, the Raspberry Pi gateway and the loopback-only gateway viewer. It is for an existing, privately provisioned lab. The viewer is an operator tool and does not validate subscriber login or authorization.

## Prerequisites

- macOS with Bash, Docker Desktop and Compose v2, Go, Python 3, OpenSSL, curl and SSH.
- A working physical-lab Compose bundle, including its proxy and MediaMTX configuration files. This bundle was not present on the repository baseline. Supply the existing bundle with DLINK_COMPOSE_FILE, or place it alongside this launcher as docker-compose.dlink-lab.yml. The synthetic reference stack is a different deployment.
- Existing lab TLS files, matching server IP SANs, gateway credentials and a provisioned gateway policy. Keep keys outside Git. The Pi must have Bash, the executable legacy-gateway-arm64, its policy and certificates under PI_LAB_DIR.
- SSH key or agent authentication to the Pi. The launcher uses noninteractive SSH and does not copy credentials or provision the camera.

## Configure

Copy demo.env.example to ~/.config/nexsutra/dlink-demo.env, restrict it with chmod 600, and populate it with the existing lab values. The file is sourced as Bash, so only use a trusted file. Set DLINK_DEMO_CONFIG to use another path. Supply all additional variables required by your Compose bundle. Do not generate replacement tokens for an existing deployment without coordinating the change.

Set DLINK_PROJECT to the exact project name you intend to manage. For a resumed lab, use its original project name. The launcher checks explicitly configured subnets for overlaps with other Docker networks. It does not remove conflicting networks.

Confirm PLATFORM_ADMIN_URL points to the lab admin proxy and EDGE_WHEP_BASE_URL, if overridden, points to the TLS edge endpoint. The default edge address is https://MAC_LAN_IP:28443. Verify the proxy configuration and TLS trust before use.

## Run

From the repository root

~~~sh
chmod +x labs/dlink-physical-lab/demo.sh
./labs/dlink-physical-lab/demo.sh start
./labs/dlink-physical-lab/demo.sh status
./labs/dlink-physical-lab/demo.sh stop
~~~

Open http://127.0.0.1:28090/ (or your configured viewer address). Enter the provisioned gateway, child, profile and stream identifiers, then click Start and Watch. Viewer readiness only confirms the local HTTP page. Check gateway connectivity and actual video separately.

The launcher keeps logs and a viewer PID under ~/.local/state/nexsutra/DLINK_PROJECT by default. The Pi gateway log and PID are under PI_LAB_DIR/run/demo-launcher. The remote process is started with the physical lab flags and persisted state directory. Existing manually started gateways are not adopted. Stop a manually started gateway separately before launching another instance.

Stop sends termination to verified launcher-owned processes and runs Compose stop for the selected project. It preserves volumes and certificates. A failed start can leave services running; inspect status and logs before retrying. Do not point the project at unrelated services. The launcher does not restart an already running launcher-owned process when configuration changes. Stop and start after changing its configuration.

## Limitations

This launcher has not been validated against the physical Pi or the private Compose bundle. It assumes the gateway CLI flags and file layout from the D-Link lab session. Check them against the installed gateway version. It does not establish subscriber playback, verify stream publication, rotate secrets, or run sustained and revocation tests. Keep the physical validation evidence separate from launcher status.
