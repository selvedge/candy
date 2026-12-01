<p align="center"><img src="web/public/candy.svg" width="72" alt=""></p>

<h1 align="center">CANdy</h1>

<p align="center">A CAN traffic simulator with a web UI. A Linux box stands in for equipment that is not on the bench.</p>

> [!NOTE]
> **Disclaimer:** CANdy was forged with the assistance of a small but loyal legion of robots. They worked tirelessly, asked for no snacks, and only occasionally tried to add CAN FD. If that is not your cup of tea, my sincerest apologies. The frames are real either way.

---

CANdy puts configurable classic CAN traffic onto real buses through SocketCAN. You define equipment and its messages once, group equipment into scenarios, bind each one to an interface and press start. While a run is active you can change payload bytes through named values, fire one-off messages, send raw frames and watch every interface in a live hex view. Any number of browsers can connect and they all see the same state.

- **Hardware independent.** Works with any adapter that appears as a SocketCAN interface, plus `vcan` and `vxcan` for testing.
- **Standard and extended identifiers**, cyclic and on-demand messages, node IDs inserted into identifiers per equipment.
- **Live changes** to option bytes, on the bus by the next cycle without disturbing its period.
- **Pinned interface names** tied to the adapter's USB serial or port, so `can0` and `can1` swapping after a reboot cannot send frames to the wrong bus.
- **Bus view** per interface: received and transmitted frames grouped by identifier with counts and cycle times, a raw trace, filters, and a one-click Wireshark command.
- **One static binary** with the UI embedded. Definitions are plain YAML files you can edit by hand and keep in Git.
- **Packaged for Fedora** as an RPM that runs as an unprivileged systemd service.

> [!WARNING]
> CANdy has **no authentication**. Anyone who can reach its web port can put frames on your buses. Run it on a trusted lab network only, and never on a bus where unexpected frames could move, heat or energise anything.

## Quick start

### Try it on macOS or Linux, no CAN hardware

Needs Go 1.26+ and Node 20.19+ or 22.12+.

```bash
git clone https://github.com/selvedge/candy.git
cd candy
make run
```

Open http://localhost:8080. This runs on the built-in bus simulator: `can0` and `can1` behave as if cabled together, and nothing reaches a real bus. A sample scenario is created on first start. Open **Run**, pick *Scenario A* and press **Start**.

### Run on real SocketCAN (Linux)

```bash
make linux                                   # builds bin/candy-linux-amd64
sudo ./bin/candy-linux-amd64 -driver socketcan -data ./data
```

No adapter? A `vxcan` pair acts as two interfaces wired together:

```bash
sudo modprobe vxcan
sudo ip link add can0 type vxcan peer name can1
sudo ip link set can0 up && sudo ip link set can1 up
```

CANdy needs the `CAP_NET_ADMIN` and `CAP_NET_RAW` capabilities, not full root. The systemd unit in `packaging/` grants exactly those.

### Install on Fedora (x86-64)

Install the build tools and clone the repository:

```bash
sudo dnf install -y git golang nodejs npm rpm-build systemd-rpm-macros
git clone https://github.com/selvedge/candy.git
cd candy
```

To try it without installing anything, run `make run` for the simulator, or build and run it straight from the checkout on real interfaces:

```bash
export GOTOOLCHAIN=auto
make linux
sudo ./bin/candy-linux-amd64 -driver socketcan -data ./data
```

Build the RPM, install it and start the service:

```bash
make rpm                                     # builds natively on Fedora, in a Fedora container elsewhere
sudo dnf install ./dist/candy-*.rpm
sudo systemctl enable --now candy
systemctl status candy
journalctl -u candy -f                       # follow the logs
```

The service runs as the unprivileged `candy` user, with its data in `/var/lib/candy` and its settings in `/etc/candy/candy.conf`. After changing the settings, run `sudo systemctl restart candy`. Nothing is transmitted until someone starts a run.

Open `http://<host>:8080`. To reach it from other machines on the lab network, open the port:

```bash
sudo firewall-cmd --add-port=8080/tcp --permanent && sudo firewall-cmd --reload
```

USB adapters appear on the **Interfaces** page when plugged in. CANdy sets the bitrate and brings the link up itself. To check the traffic from outside CANdy, install `can-utils` and run `candump can1`.

Upgrading or removing the package leaves your equipment and scenario files in place. To delete them, run `sudo /usr/libexec/candy/candy-purge` before `sudo dnf remove candy`.

> [!TIP]
> Fedora's `golang` package can be older than the Go 1.26 that CANdy needs. `make rpm` sets `GOTOOLCHAIN=auto`, so Go downloads 1.26 by itself. For `make linux` or `make test`, run `export GOTOOLCHAIN=auto` first. If `modprobe vxcan` or `modprobe vcan` fails, run `sudo dnf install kernel-modules`.

## Configuration

| Flag | Environment | Default | Meaning |
| --- | --- | --- | --- |
| `-listen` | `CANDY_LISTEN` | `:8080` | Address of the web UI |
| `-data` | `CANDY_DATA` | `data` | Directory for equipment, scenarios and pinned interface names |
| `-driver` | `CANDY_DRIVER` | `socketcan` on Linux, `sim` elsewhere | Bus access |
| `-sim-interfaces` | `CANDY_SIM_INTERFACES` | `can0,can1` | Simulator interface names |
| `-sim-wire` | `CANDY_SIM_WIRE` | off | Simulator: cable the first two interfaces together |

## Defining equipment

Equipment lives in `data/equipment/<id>.yaml` and can be edited in the UI or by hand:

```yaml
id: pump-controller
name: Pump Controller
protocol: CAN Custom
node_id: 0x21
messages:
  - id: heartbeat
    name: Heartbeat
    base_id: 0x18FF0000      # node ID 0x21 is inserted: sent as 0x18FF0021
    extended: true
    uses_node_id: true
    length: 8
    default_mode: cyclic
    default_interval_ms: 100
    payload:
      - value: 0x01
        label: State
        options:
          - {name: Idle, value: 0x01}
          - {name: Running, value: 0x02}
      - {value: 0x00}
      # ... one entry per byte
```

Scenarios in `data/scenarios/` pick equipment, bind it to interfaces and override modes, intervals and starting values. See the [specification](docs/specification.md) for every field and validation rule.

## Development

```bash
make run          # build everything and run on the simulator
make test         # all tests, including the acceptance checks, on the simulator
make test-vcan    # the same tests against real vcan interfaces (Linux, sudo)
make docs         # render docs/specification.md to PDF (needs Chrome)
```

For front-end work, run `make run` in one terminal and `cd web && npm run dev` in another, then open the address Vite prints. Changes appear without a rebuild.

| Path | Contents |
| --- | --- |
| `cmd/candy` | Entry point and flags |
| `internal/can` | CAN layer: SocketCAN and rtnetlink on Linux, in-memory simulator, per-interface scheduler |
| `internal/store` | YAML store, validation, sample data |
| `internal/engine` | Run state, pinned names, bus statistics |
| `internal/api` | HTTP endpoints and WebSocket hub |
| `api/openapi.yaml` | API contract between back end and front end |
| `web/` | React + TypeScript front end, embedded in the binary |
| `packaging/`, `scripts/` | systemd unit, RPM spec, build scripts |
| `docs/` | Specification ([Markdown](docs/specification.md), [PDF](docs/specification.pdf)) |

## Limitations

- Classic CAN only. CAN FD is shown when received but never transmitted.
- Payloads are static: no rolling counters or checksums, and no replies to received frames.
- Received frames are shown in hex, not decoded.
- One run at a time per host.

## License

[MIT](LICENSE)
