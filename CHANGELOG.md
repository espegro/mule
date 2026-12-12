# Changelog

## Unreleased

- Drain active tunnels on SIGINT and SIGTERM up to `--shutdown-timeout`, including when metrics are enabled.
- Release blocked TCP connections on transport errors and publish byte counts during transfers.
- Share the agent connection limit across forward and reverse services, report forward listener failures and stagger reconnects.
- Require a server secret path even with `check-config --skip-secrets` and index service lookups by agent ID.

## v2.0.6 - 2026-10-10

- Close active server connections during shutdown so agents can reconnect cleanly.
- Handle short writes when sending control frames and start agent reconnect maintenance after listeners are ready.
- Reject duplicate forward and reverse service mappings.

## v2.0.5 - 2026-08-28

- Make plain `make` build Mule and add a one-command agent/bootstrap flow.
- Let the server installer import multiple collected agent keys and generate the complete default multi-agent configuration.

## v2.0.4 - 2026-08-28

- Add config-first CLI help, `mule help COMMAND`, and `mule check-config`.
- Make the systemd installer prefer validated YAML files while retaining explicit inline configuration for simple setups.
- Align system and user systemd examples with config-file operation and run system services as the dedicated `mule` account.
- Add one complete default-deployment walkthrough for a server-side service shared with multiple client machines.

## v2.0.3 - 2026-08-28

- Add ready-to-run YAML examples for forward, reverse, combined, multi-agent, and explicit agent-to-agent lab setups.
- Add a systemd installer for the binary, system user, shared secret, basic YAML configuration, and hardened unit.
- Preserve and validate secrets atomically across installer updates, back up replaced files, verify generated units, restart active services, and reject unsupported privileged listeners.
- Separate probe and agent TLS identities while retaining compatibility with older peers, preventing reconnects from getting stuck as probes.
- Apply pending-dial limits only while dialing, bound reverse connections, and surface failed reverse listeners.
- Reject unknown YAML fields, extra YAML documents, negative limits, and invalid timeout values.
- Require Go 1.26.6 for release builds to include current standard-library security fixes.


## v2.0.2 - 2026-07-11

- Document GPG verification of release checksums.
- Add bounded exponential backoff for agent reconnect attempts.
- Add JSON connection status on `/status`, functional connection metrics, and useful connection/stream debug logging.

## v2.0.1 - 2026-07-10

- Rename systemd examples from `mule-forward`/`mule-exit` to `mule-agent`/`mule-server`.
- Add a user-mode systemd agent example.
- Prefer Go 1.26.5 or newer for builds and require it for releases.
- Bound concurrent probe connections and include probe dials in the global dial limit.
- Prevent `keygen` from overwriting existing files and validate secret file metadata on the opened file.

## v2.0.0

- Replace the old `forward`/`exit` model with `server`/`agent`.
- Add first-class forward and reverse directions:
  - forward: listener on agent, target on server
  - reverse: listener on server, target on agent
- Add per-agent secrets and policy keyed by verified TLS identity.
- Add service-based control protocol with explicit `direction` and `service`.
- Add `mule probe --direction forward|reverse --service SERVICE`.
- Add server and agent YAML config support.
- Drop backward compatibility with the experimental 1.x CLI and config model.
- Add cross-platform release builds for Linux, macOS, and Windows.

## v1.1.0

- Add multi-client `exit` mode with per-client secret files and route ACLs.
- Add YAML config support for `mule exit --config`.
- Add CLI bridge flags for multi-client mode: `--client id=secret-file` and `--route id:route=target`.
- Add `mule probe` to verify QUIC authentication and route authorization from the forward side.
- Log verified `client_id` on exit connections and stream events.
- Document multi-client operation, route ACLs, and probe usage.

## v1.0.1

- Lower Go module requirement to Go 1.24 for source builds on platforms where Go 1.26 toolchain download is unavailable.
- Use `golang.org/x/crypto/hkdf` for broader toolchain compatibility.
- Document one exit accepting multiple forwarders.

## v1.0.0

- Initial release.
- Add encrypted TCP forwarding over QUIC/UDP.
- Add `forward`, `exit`, `keygen`, `check`, and `version` commands.
- Add static multi-route forwarding, mutual TLS authentication from shared secret files, metrics, systemd examples, and integration tests.
