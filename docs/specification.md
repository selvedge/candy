# CANdy: CAN Traffic Simulator Specification v0.2

Version 0.2 · December 2026 · https://github.com/selvedge/candy

**Revision v0.2.** Brought in line with the v1 build: CAN FD and bit rate switching are dropped (classic CAN only, standard and extended identifiers), equipment gains a free-text protocol field, the interfaces panel becomes an Interfaces page, the product is styled CANdy, and the technical risk in 9.4 is retired. Section 9 is rewritten as a design record. Changes are summarised in section 11.

## 1. Purpose and scope

CANdy transmits configurable CAN traffic onto real buses so that a Linux box can stand in for equipment that is not physically present. An operator defines equipment and its messages once, groups equipment into named scenarios, runs a scenario against physical CAN interfaces, and changes payloads or fires one-off messages while it runs.

The tool is named CANdy, written with "CAN" in capitals in the UI. The binary, the RPM and the systemd service all use the lowercase name `candy`.

**In scope for v1**

- Multiple physical CAN interfaces on one Linux host, addressed through SocketCAN so the software is independent of adapter hardware.
- Classic CAN frames of 0 to 8 bytes, with standard (11-bit) and extended (29-bit) identifiers.
- Proprietary message sets entered by hand as identifiers and bytes.
- Timed periodic transmission and operator-triggered one-off transmission.
- Live modification of payload bytes during a run, through named enumerated values.
- A live hex view of transmitted and received frames per interface.
- A browser-based interface served from the box.

**Out of scope for v1**

- Reactive behaviour: no message is sent in response to a received frame.
- Rolling counters, checksums or any computed payload content.
- Decoding of received frames into named signals. Receive is hex only.
- DBC or other definition file import.
- User accounts, roles and permissions.
- Multiple instances of the same equipment in one scenario.
- Trace recording to disk and replay.
- CAN FD frames and bit rate switching. Received FD frames from other nodes are still shown in the bus view, but CANdy never transmits them.

## 2. Glossary

| Term | Meaning |
| --- | --- |
| Equipment | A stubbed device. Owns a protocol label, a node ID and a list of message definitions. Defined once in the library. |
| Message | A CAN frame definition belonging to one equipment: identifier, standard or extended format, length, default payload and option bytes. |
| Option byte | A payload byte the operator may change. It carries a list of named values, shown as a dropdown. |
| Fixed byte | A payload byte with one value that the operator does not change during a run. |
| Scenario | A named set of equipment, each bound to an interface, with a choice of which messages run cyclically, which are on demand, and any overrides. |
| Cyclic message | A message the tool transmits repeatedly at a set interval while the scenario runs. |
| On-demand message | A message transmitted once each time the operator presses its send button. |
| Raw send | A free-form frame typed by the operator: any identifier and bytes, sent once on a chosen interface. |
| Interface | A SocketCAN network device on the host, for example `can0`. |
| Run | The period between starting and stopping a scenario. Runtime changes belong to the run until explicitly saved. |

## 3. System architecture

One backend service on the Linux box owns every CAN interface and holds the single source of truth for what is running. Browsers are thin clients: any number can connect, and all of them see and drive the same state.

```
 Browsers (any number)         Browser      Browser      Browser
                                  \            |            /
                                   HTTP JSON + WebSocket (:8080)
                                              |
 candy service      +---------------------------------------------------+
 (one process,      |  API and UI   endpoints, WebSocket hub, embedded  |
  systemd)          |               React front end                     |
                    |---------------------------------------------------|
                    |  Engine       run state, pinned names, stats      |
                    |---------------------------------------------------|
                    |  CAN layer    sockets, netlink, schedulers        |
                    |  Store        YAML files in the data directory    |
                    +---------------------------------------------------+
                                              |
 Linux kernel                    SocketCAN (raw CAN sockets, rtnetlink)
                                    /         |          \
 Interfaces                     can0        can1        vcan0 ...
```

The engine holds the only copy of run state, so every browser sees the same thing.

### 3.1 Layers

| Layer | Responsibility | Must not |
| --- | --- | --- |
| CAN layer | Enumerate SocketCAN interfaces, report their state, register and update cyclic transmissions, send single frames, read received frames with timestamps. | Know anything about equipment or scenarios. |
| Engine | Load a scenario, resolve identifiers, map equipment to interfaces, hold live run state, apply runtime changes, compute per-ID receive statistics. | Talk to sockets directly or render HTML. |
| Store | Read and write equipment and scenario definitions as files. Validate them on load. | Hold run state. |
| API and UI | Serve pages, accept operator actions, push live state and bus data to every connected browser. | Contain business rules. |

### 3.2 Technology choices

| Concern | Choice | Reason |
| --- | --- | --- |
| Bus access | Linux SocketCAN | Every adapter appears as a network interface, so the tool is hardware independent. |
| Cyclic timing | Go timers inside the service, one scheduler per interface | Absolute deadlines, so a late wake-up never shifts later periods. Measured: 50.005 ms mean and 1.05 ms worst jitter on macOS, 4.7 ms worst jitter in a Fedora VM (NF-1). The kernel broadcast manager stays available as a fallback. |
| Backend language | Go | Compiles to one static binary with the front end embedded. That makes the RPM trivial and leaves no runtime dependency on the target box. |
| CAN library | A thin in-house layer: raw CAN sockets through `golang.org/x/sys/unix`, interface control through rtnetlink using the message helpers of `github.com/vishvananda/netlink/nl` | Pure Go and a few hundred lines. `go-canbus` was not needed; see 9.4. An in-memory simulator implements the same interface for development on macOS and for tests. |
| Web framework | Go standard library HTTP server, plus `github.com/coder/websocket` | JSON HTTP endpoints and WebSockets in one process. An OpenAPI document (`api/openapi.yaml`) is the contract between back end and front end. |
| Front end | React with TypeScript, built with Vite and embedded in the Go binary | One client-side state store, fed by the WebSocket, drives every view. That is simpler than mixing server-rendered fragments with separate live-view scripts. |
| UI components | shadcn/ui, with Tailwind CSS | Its components are copied into the repository as source, so there is no runtime dependency and everything still embeds in the one binary. It supplies the tables, dropdowns, dialogs, tabs and notices the UI needs. |
| Live data | JSON over a WebSocket into that store | Run state, interface state and bus statistics are pushed to every browser, throttled. |
| Persistence | YAML files in a data directory | Small data, human readable, diffable, versionable in Git. |

### 3.3 Process model

- One long-running service, started by systemd, not transmitting until an operator starts a scenario.
- One run at a time across the whole box. A scenario may span several interfaces.
- One reader per interface feeds received frames into the engine. The engine aggregates and publishes at a throttled rate.
- Run state lives in memory. It is lost on service restart, and the bus goes quiet.

## 4. Data model

Messages are defined once, on the equipment. A scenario never redefines a message; it only selects, binds and overrides.

### 4.1 Equipment

| Field | Type | Notes |
| --- | --- | --- |
| `id` | slug | Unique, stable key used by scenarios. |
| `name` | string | Display name. |
| `protocol` | string, optional | Free text naming the equipment's protocol, for example `CANopen`, `J1939` or `CAN Custom`. A label only: it does not change how frames are built. |
| `node_id` | integer, optional | Omit when the equipment's protocol has no node ID. One instance per scenario, so it is fixed per equipment. |
| `node_id_shift` | integer, default 0 | Bit position of the node ID's lowest bit within the identifier. Set per equipment, because each protocol places it differently. |
| `node_id_width` | integer, default 8 | Number of identifier bits the node ID occupies. `node_id` must fit in this many bits. |
| `messages` | list of Message | At least zero. |

### 4.2 Message

| Field | Type | Notes |
| --- | --- | --- |
| `id` | slug | Unique within the equipment. |
| `name` | string | Display name. |
| `base_id` | integer (hex in files) | The full identifier. When `uses_node_id` is true, the node ID bits are left as zero here. |
| `extended` | boolean | True for 29-bit, false for 11-bit. Set per message, so one equipment may mix both. |
| `uses_node_id` | boolean, default false | If false, `base_id` is transmitted exactly as written. If true, the node ID is inserted at the equipment's `node_id_shift` and `node_id_width`. |
| `length` | integer | 0 to 8. |
| `default_mode` | `cyclic` or `on_demand` | How the message behaves unless a scenario says otherwise. |
| `default_interval_ms` | integer | Required when `default_mode` is `cyclic`. Minimum 10. |
| `payload` | list of Byte | Exactly `length` entries. |

The identifier is the source of truth and the node ID is an optional convenience on top of it. An equipment with no node ID concept, or with an unusual layout, simply writes full identifiers and leaves `uses_node_id` false.

### 4.3 Byte

A byte is either fixed or an option byte.

| Field | Type | Notes |
| --- | --- | --- |
| `value` | integer 0 to 255 | For a fixed byte: its value. For an option byte: the default. |
| `label` | string, optional | Name shown beside an option byte, for example `Mode`. |
| `options` | list of name and value pairs, optional | Presence makes this an option byte. The default `value` must be one of the listed values. |

### 4.4 Scenario

| Field | Type | Notes |
| --- | --- | --- |
| `id` | slug | Unique. |
| `name` | string | Display name. |
| `interfaces` | list | Per interface: pinned name and nominal bitrate. |
| `equipment` | list of entries | One entry per equipment in the scenario. An equipment appears at most once. |

Each equipment entry holds:

| Field | Type | Notes |
| --- | --- | --- |
| `equipment_id` | slug | Reference into the library. |
| `interface` | device name | Must be one of the scenario's interfaces. |
| `messages` | map keyed by message `id` | Optional per-message settings below. A message not listed uses its equipment defaults. |

Per-message scenario settings:

| Field | Type | Notes |
| --- | --- | --- |
| `mode` | `cyclic`, `on_demand` or `disabled` | Overrides `default_mode`. `disabled` hides the message from the run. |
| `interval_ms` | integer | Overrides `default_interval_ms`. |
| `overrides` | map of byte index to value | Starting value for option bytes. Each value must be one of that byte's options. |

### 4.5 Storage layout

```
data/
  equipment/
    <equipment-id>.yaml
  scenarios/
    <scenario-id>.yaml
```

Example equipment file:

```yaml
id: pump-controller
name: Pump Controller
protocol: CAN Custom
node_id: 0x21
node_id_shift: 0
messages:
  - id: heartbeat
    name: Heartbeat
    base_id: 0x18FF0000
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
          - {name: Fault, value: 0xFF}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
```

The identifiers and values in this example are placeholders, not taken from any real equipment.

Files written by earlier versions may still carry `fd`, `brs` or `data_bitrate` keys. They load, the keys are ignored, and they disappear on the next save. A message longer than 8 bytes is reported as invalid and must be shortened by hand.

### 4.6 Validation rules

- An identifier, after the node ID is applied, must fit in 11 bits when `extended` is false and 29 bits when true.
- `length` outside 0 to 8 is rejected.
- When `uses_node_id` is true, the node ID bits of `base_id` must be zero.
- Every file is decoded strictly: an unknown key is an error that names the key.
- A scenario that references a missing equipment or message is rejected on load, with the offending key named. A scenario bound to an interface that is not currently present still loads, with that binding flagged, and cannot start until every equipment is bound to a present interface.
- Two cyclic messages in one scenario that resolve to the same identifier on the same interface produce a warning, not an error.

### 4.7 Bundled sample data

CANdy ships with three sample equipment and one sample scenario, so a fresh install can transmit without anyone writing YAML first. Every identifier, payload and bitrate below is invented and is a proposal to change.

| Equipment | Protocol | Node ID | Messages |
| --- | --- | --- | --- |
| Test Equipment A | CAN Custom | 0x0A | Heartbeat: 29-bit, 8 bytes, cyclic at 100 ms, with one option byte (State: Idle, Running, Fault). Command: 29-bit, 8 bytes, on demand. |
| Test Equipment B | CAN Custom | none | Status: 11-bit, 8 bytes, cyclic at 50 ms. |
| Test Equipment C | CANopen | 0x0C | Heartbeat: 29-bit, 8 bytes, cyclic at 1,000 ms. Reset: 11-bit, 2 bytes, on demand. |

Between them the three cover both identifier lengths, payloads shorter than 8 bytes, an equipment with no node ID, an option byte, and both cyclic and on-demand messages.

**Scenario A** puts Test Equipment A and B on `can0` and Test Equipment C on `can1`. Both interfaces are set to 500 kbit/s.

- The sample files are written only when the data directory is empty at first start. They are ordinary files: editable, deletable, and never restored or overwritten by an upgrade.
- If `can0` or `can1` is not present, Scenario A loads with those bindings flagged and the operator reassigns them in the scenario editor, or renames a pinned interface to `can0` or `can1` on the Interfaces page.
- Transmitted frames appear in hex in the bus view's transmitted table. With `can0` wired to `can1` and terminated, each adapter acknowledges the other, and each interface's received table shows the other's frames. That is the simplest end-to-end check on real hardware.
- A single real adapter with nothing else on the bus gets no acknowledgement, so its frames are retried and the interface reports errors. That is a property of CAN, not a fault in CANdy.
- Scenario A must not be run on a bus with real equipment attached. Its invented identifiers could collide with real messages.

### 4.8 Pinned interface names

Scenarios bind to pinned names, never to kernel names. Linux hands out `can0`, `can1` and so on in detection order, so two adapters can swap names after a reboot or replug. CANdy keeps a table in `data/interfaces.yaml` that maps each physical adapter's identity to a pinned name, and resolves pinned names to whatever the kernel calls the adapter at that moment.

| Adapter kind | Identity used |
| --- | --- |
| USB adapter with a unique serial number | USB vendor, product and serial number, plus the channel index on multi-channel adapters |
| USB adapter without a unique serial number | The USB port it is plugged into, plus the channel index |
| Built-in, PCI or SPI interface | Its device path |
| Virtual `vcan` interface | Its kernel name |

- An adapter seen for the first time is pinned automatically. Its default pinned name is its kernel name at that moment, and the operator can rename it, for example to `engine-bus`.
- CANdy does not rename interfaces in the kernel. Other tools on the box still see kernel names, so the UI shows both, and the Wireshark button copies the kernel name.
- A pinned adapter that is unplugged stays in the table and shows as absent. Scenarios bound to it follow SC-9.
- An adapter identified by USB port that is moved to another port appears as a new adapter. Two identical adapters without serial numbers that trade ports cannot be told apart, so the wrong-bus risk remains for that hardware.

## 5. Functional requirements

Each requirement has a stable ID so tests and commits can reference it. "Shall" marks a v1 obligation.

### 5.1 Interfaces (IF)

| ID | Requirement |
| --- | --- |
| IF-1 | The system shall list every SocketCAN interface present on the host, with its name, up or down state and configured bitrates. |
| IF-2 | The system shall support at least four interfaces in use at once. |
| IF-3 | The system shall work with any adapter that presents a SocketCAN device, including virtual `vcan` devices for testing. |
| IF-4 | The system shall transmit and receive classic CAN frames with standard and extended identifiers. Received CAN FD frames shall be shown in the bus view; CAN FD is never transmitted. |
| IF-5 | The system shall report an interface that disappears or enters bus-off during a run, and shall continue running the other interfaces. |
| IF-6 | The system shall apply the scenario's bitrate to each interface when a run starts, switching FD mode off and bringing the interface up if needed. |
| IF-7 | The system shall detect CAN interfaces as they are plugged in or removed, without a service restart. |
| IF-8 | The operator shall be able to set an interface's bitrate from the UI. |
| IF-9 | The operator shall be able to take an interface down and bring it back up from the UI, to recover a stuck or bus-off interface. |
| IF-10 | When an interface is taken down or reconfigured during a run, its cyclic messages shall stop, and shall resume automatically once it is up again. |
| IF-11 | The operator shall be able to move an equipment to a different interface, including during a run. Its messages shall stop on the old interface before starting on the new one. |
| IF-12 | The system shall give each physical adapter a pinned name tied to its identity as defined in section 4.8, and shall keep that name across reboots, replugs and changes of kernel name. |
| IF-13 | Scenarios shall bind equipment to pinned names. The system shall never transmit a scenario's frames on an adapter other than the one its pinned name identifies. |
| IF-14 | The operator shall be able to rename a pinned name and to remove the pin of an absent adapter. Renaming shall update every scenario that uses the name. |
| IF-15 | The UI shall show, for each adapter, its pinned name, its current kernel name and the identity it is pinned by, and shall mark adapters that are pinned by USB port because they have no unique serial number. |

### 5.2 Equipment library (EQ)

| ID | Requirement |
| --- | --- |
| EQ-1 | The operator shall be able to create, rename, duplicate and delete an equipment. |
| EQ-2 | The operator shall be able to set an equipment's node ID. |
| EQ-3 | The operator shall be able to add, edit, duplicate and delete messages on an equipment, with every field in section 4.2. |
| EQ-4 | The operator shall be able to mark any payload byte as an option byte and give it a label and a list of named values. |
| EQ-5 | The system shall show the resolved transmit identifier for each message, updating when the node ID or base ID changes. |
| EQ-6 | The system shall refuse to delete an equipment that a scenario references, and shall name the scenarios. |
| EQ-7 | The system shall reject invalid definitions per section 4.6 and state which field failed. |

### 5.3 Scenarios (SC)

| ID | Requirement |
| --- | --- |
| SC-1 | The operator shall be able to create, rename, duplicate and delete a scenario. |
| SC-2 | The operator shall be able to add equipment from the library to a scenario and remove it. |
| SC-3 | The operator shall be able to bind each equipment in a scenario to one interface. Any number of equipment may share an interface. |
| SC-4 | For each message of each equipment in the scenario, the operator shall be able to choose cyclic, on demand or disabled. |
| SC-5 | The operator shall be able to override a cyclic message's interval within the scenario. |
| SC-6 | The operator shall be able to set starting values for option bytes within the scenario. |
| SC-7 | A change to an equipment definition shall appear in every scenario that uses it, without editing the scenario. |
| SC-8 | On first start with an empty data directory, the system shall create the three sample equipment and the sample scenario defined in section 4.7. It shall never recreate or overwrite them afterwards. |
| SC-9 | A scenario bound to an interface that is not present shall load with that binding flagged, and shall refuse to start until every equipment is bound to a present interface. |

### 5.4 Running (RUN)

| ID | Requirement |
| --- | --- |
| RUN-1 | The operator shall be able to start a scenario. All its cyclic messages shall begin transmitting on their bound interfaces. |
| RUN-2 | The operator shall be able to stop the run. All transmission shall cease. |
| RUN-3 | A stop-all control shall be visible on every page while a run is active. |
| RUN-4 | The operator shall be able to pause and resume an individual cyclic message, and all messages of one equipment, during a run. |
| RUN-5 | The operator shall be able to change an option byte during a run by selecting another named value. The new value shall be on the bus by the next scheduled transmission of that message. |
| RUN-6 | The operator shall be able to send an on-demand message once per button press, using its current option byte values. |
| RUN-7 | The operator shall be able to send a raw frame on a chosen interface by typing an identifier, standard or extended format, and up to 8 hex data bytes. |
| RUN-8 | Runtime changes shall not alter the saved scenario unless the operator chooses to save them. |
| RUN-9 | The operator shall be able to save current runtime values back to the scenario, and to reset them to the saved values. |
| RUN-10 | The system shall allow only one active run at a time and shall refuse a second start with a clear message. |
| RUN-11 | The system shall not transmit anything after service start or reboot until an operator starts a run. |
| RUN-12 | A run shall continue when every browser disconnects. |

### 5.5 Monitoring (MON)

| ID | Requirement |
| --- | --- |
| MON-1 | For each interface, the system shall show received frames grouped by identifier: identifier, frame format, length, latest data in hex, frame count, measured cycle time and time since last seen. |
| MON-2 | For each interface, the system shall show transmitted frames in the same grouped form. |
| MON-3 | The system shall offer a raw chronological trace per interface, with timestamp, direction, identifier and hex data, that the operator can pause and clear. |
| MON-4 | The raw trace shall hold a bounded number of recent frames in the browser, default 2,000 per interface. |
| MON-5 | The operator shall be able to filter the grouped view and the trace by identifier or identifier range. |
| MON-6 | The operator shall be able to clear the receive statistics. |
| MON-7 | The system shall display error frames and interface state changes in the trace. |
| MON-9 | For each interface, the UI shall provide a button that copies a Wireshark launch command to the clipboard, with that interface's name filled in, for example: sudo wireshark -k -i can0. CANdy itself shall serve no capture data. |

### 5.6 Multiple operators (MU)

| ID | Requirement |
| --- | --- |
| MU-1 | Every connected browser shall show the same run state. |
| MU-2 | A change made in one browser shall appear in every other browser within one second. |
| MU-3 | The system shall show how many browsers are connected. |
| MU-4 | When two operators save the same definition, the second save shall be refused if the file changed since it was opened, and the operator told so. |

## 6. UI specification

The interface has four sections, each a tab in the header: Equipment, Scenarios, Run and Interfaces. A persistent header shows the CANdy logo, the tabs, the run status, the active scenario name, the connected browser count and the stop-all button. Header contents, sidebars and page content share one centered column with margins on both sides; extra screen width becomes margin.

### 6.1 Equipment section

1. **Equipment list.** A card on the left listing every equipment by name, protocol and node ID, with an add button.
2. **Equipment detail.** Selecting an equipment shows its name, protocol and node ID fields, then a table of its messages: name, resolved ID, standard or extended, length, default mode and default interval.
3. **Message detail.** Selecting a message row opens its editor: the fields from section 4.2, then one row per payload byte showing index, value in hex, an optional label and, for option bytes, the list of named values with add and remove controls.
4. Saving validates the whole equipment and either writes the file or shows the failing field.

### 6.2 Scenarios section

1. **Scenario list.** Every scenario by name, with add, duplicate and delete.
2. **Interface setup.** For the selected scenario, the interfaces it uses and each one's bitrate.
3. **Equipment in scenario.** A picker to add equipment from the library. Each added equipment shows an interface dropdown.
4. **Per-equipment message table.** Every message of that equipment with a mode selector (cyclic, on demand, disabled), an interval field for cyclic messages, and dropdowns for each option byte's starting value. Values that differ from the equipment default are outlined in orange, with a legend. Every equipment's table uses the same column widths so the tables line up.
5. A start button on the scenario opens the Run section with that scenario active.

### 6.3 Run section

1. **Controls.** Start, stop, save runtime values to scenario, reset to saved values.
2. **Transmit panel.** Grouped by equipment, then by message.
   - A cyclic message row shows name, resolved ID, interval, current payload in hex, a pause or resume toggle and one dropdown per option byte.
   - An on-demand message row shows the same, with a send button in place of the toggle, and a count of sends.
3. **Raw send box.** One per interface: identifier in hex, standard or extended, data bytes in hex (at most 8), send button. The last ten raw frames sent are kept for resending.
4. **Bus view.** One tab per interface, each with a received table and a transmitted table grouped by identifier (MON-1, MON-2), stacked one above the other, and a toggle to the raw trace (MON-3).
5. **Status line per interface.** Up or down, error state, frames per second in and out.

**Wireshark button.** Each interface tab in the bus view carries one small, unlabelled Wireshark icon button beside the trace toggle, with a tooltip. Pressing it copies `sudo wireshark -k -i <interface>` to the clipboard, with the interface name filled in, and confirms with a brief notice (MON-9). The command is meant to be pasted into a terminal on the CANdy box itself, by someone with sudo rights and a graphical session there. CANdy does not launch Wireshark and does not stream captures over the network.

### 6.4 Behaviour rules

- Destructive actions (delete equipment, delete scenario, stop run) ask for confirmation, except stop-all, which acts at once.
- Definitions cannot be edited for the scenario that is currently running. Other scenarios and unrelated equipment remain editable.
- Grouped tables refresh at most five times a second regardless of bus load.
- Hex is shown as two uppercase digits per byte, space separated. Identifiers are shown as three hex digits for standard and eight for extended.

### 6.5 Interfaces page

A page of its own, reached from the Interfaces tab in the header on every page, whether or not a run is active. A red dot on the tab flags an interface that is faulted or bus-off.

- **List.** Every detected interface with its name, adapter type, state (up, down, error passive, bus-off), bitrate, error counters and the equipment currently assigned to it. Interfaces appear and disappear as adapters are plugged and unplugged.
- **Configuration.** Bitrate per interface. Applying a change takes the interface down, reconfigures it and brings it back up. Virtual interfaces have no bitrate to set.
- **Recovery.** Down, up and restart buttons per interface, for when a bus gets stuck.
- **Assignment.** Each equipment in the active scenario can be moved to another interface from a dropdown.
- Changes made here during a run are runtime changes: they do not alter the saved scenario until the operator saves (RUN-8).

**Pinned names.** Each row in the interfaces list leads with the adapter's pinned name, editable in place, with its current kernel name and its identity shown in smaller text beside it. Adapters pinned by USB port carry a warning marker. Absent adapters stay listed, greyed out, with a control to remove the pin.

### 6.6 Logo

The logo is a red silhouette of a wrapped bonbon: a circle with a twisted wrapper end fanning out on each side.

- One flat red, no outline, shading or inner detail, so it stays recognisable at favicon size.
- Supplied as a single SVG and embedded in the binary with the rest of the front end.
- Lives in one file, `web/public/candy.svg`, used both in the page header and as the browser tab icon.
- Shown in the page header beside the name CANdy, with "CAN" in the logo red.

## 7. Non-functional requirements

The 50 ms fastest interval is a hard requirement. The other numeric targets are working assumptions (see A7) and may be tightened or relaxed as real buses are measured.

| ID | Area | Requirement |
| --- | --- | --- |
| NF-1 | Timing | Cyclic messages at intervals of 50 ms and above shall hold a mean period within 1% of nominal, with jitter under 5 ms, on an otherwise idle host. |
| NF-2 | Timing | Cyclic timing shall not degrade when browsers connect, disconnect or load pages. |
| NF-3 | Latency | An on-demand or raw send shall reach the bus within 50 ms of the button press on a local network. |
| NF-4 | Load | The system shall handle 2,000 received frames per second per interface without dropping frames from the statistics. |
| NF-5 | Safety | The service shall stop all transmission on shutdown, on crash and on stop-all. Cyclic jobs shall not outlive the process. |
| NF-6 | Safety | A transmit failure on one message shall be reported and shall not stop other messages. |
| NF-7 | Deployment | The tool shall be delivered as an RPM that installs with the distribution's package manager and runs as a systemd service. Target: the latest stable Fedora release on x86-64. |
| NF-8 | Privilege | The service shall not run as root. Its systemd unit shall grant it only the network admin and raw socket capabilities it needs to manage interfaces. |
| NF-9 | Access | The UI shall be reachable from other machines on the same network. There is no authentication in v1, so the box belongs on a trusted lab network only. |
| NF-10 | Testability | Every requirement in section 5 shall be testable against virtual `vcan` interfaces with no hardware attached, apart from bit-timing behaviour. |
| NF-11 | Data | Definition files shall remain hand-editable. The service shall pick up files changed on disk when the page is reloaded. |
| NF-12 | Logging | The service shall log starts, stops, runtime changes and errors with timestamps to the system journal. |
| NF-13 | Packaging | The package shall be self-contained: it shall contain one statically linked binary with the front end embedded, and shall need no internet access and no language runtime on the target box. |
| NF-14 | Packaging | Installing shall create a dedicated system user, install the systemd unit and enable the service. Program files, configuration and the data directory shall live in separate standard locations. |
| NF-15 | Packaging | Upgrading or removing the package shall leave equipment and scenario files untouched. Only an explicit purge shall delete them. |
| NF-16 | Packaging | The RPM shall be built by one scripted, repeatable command from a clean checkout. |

NF-9 is a weak point worth stating plainly: anyone who can reach the box's web port can put frames on a real bus. If the equipment under test can move, heat or energise anything, that needs more than a trusted network.

## 8. Acceptance criteria

These are the executable checks to write first. Each runs against `vcan` interfaces, with a second socket on the same interface acting as the observer.

| ID | Covers | Given | When | Then |
| --- | --- | --- | --- | --- |
| AC-1 | RUN-1, NF-1 | A scenario with one cyclic message at 50 ms on `vcan0` | The run is started and observed for 10 s | The observer sees 200 frames, plus or minus 2, with the defined ID and payload |
| AC-2 | RUN-2, NF-5 | AC-1 is running | Stop is pressed | No further frames appear within 200 ms and none after |
| AC-3 | RUN-5 | A cyclic message with an option byte at index 0, values Idle 0x01 and Running 0x02 | The operator selects Running | Byte 0 is 0x02 in every frame from the next cycle on, and the period is not disturbed |
| AC-4 | RUN-8, RUN-9 | AC-3 has been performed | The run is stopped and restarted without saving | Byte 0 is 0x01 again. After save and restart it is 0x02 |
| AC-5 | RUN-6 | An on-demand message | Send is pressed three times | The observer sees exactly three frames |
| AC-6 | RUN-7 | A run is active | A raw extended frame of 8 bytes is sent on `vcan1` | The observer on `vcan1` sees that frame once, and `vcan0` sees nothing |
| AC-7 | EQ-5, section 4.2 | An equipment with node ID 0x21 and a message with base ID 0x18FF0000 using the node ID | The scenario runs | Frames carry ID 0x18FF0021, extended |
| AC-8 | SC-3, IF-2 | Two equipment bound to `vcan0` and `vcan1` | The run is started | Each interface carries only its own equipment's frames |
| AC-9 | SC-7 | A scenario using an equipment | A message's fixed byte is edited in the library and the scenario is restarted | The new byte is transmitted with no scenario edit |
| AC-10 | MON-1 | An external sender puts ID 0x123 on `vcan0` every 100 ms | The bus view is open for 5 s | The received table shows one row for 0x123 with a count near 50 and a cycle time near 100 ms |
| AC-11 | MU-1, MU-2 | Two browsers are connected | One changes an option byte | The other shows the new value within 1 s |
| AC-12 | RUN-12 | A run is active | All browsers are closed for 30 s | Transmission continues uninterrupted |
| AC-13 | RUN-11 | A run is active | The service is restarted | Nothing is transmitted until an operator starts a run |
| AC-14 | EQ-7, section 4.6 | A message with length 12 | Save is pressed | The save is refused and the length field is named |
| AC-15 | EQ-6 | An equipment used by a scenario | Delete is pressed | The delete is refused and the scenario is named |
| AC-16 | IF-5 | A run across two interfaces | One interface is brought down | The fault is shown and the other interface keeps transmitting |
| AC-17 | IF-9, IF-10 | A run with a cyclic message on vcan0 | The interface is taken down, then brought up, from the UI | Frames stop while it is down and resume within 1 s of it coming up, without restarting the run |
| AC-18 | IF-11 | A run with one equipment on vcan0 | The equipment is moved to vcan1 during the run | Its frames stop on vcan0 and appear on vcan1, and no frame appears on both |
| AC-19 | IF-7 | The service is running | A new vcan interface is created on the host | It appears on the Interfaces page within 2 s, with no restart |
| AC-20 | SC-8, section 4.7 | A fresh install with an empty data directory and two interfaces | The service starts, Scenario A is bound to the two interfaces and started | Test Equipment A and B frames appear only on the first interface and Test Equipment C frames only on the second, at their defined intervals |
| AC-21 | SC-8 | A sample equipment file has been edited and another deleted | The service is restarted | The edit is kept and the deleted file is not recreated |
| AC-22 | SC-9 | A scenario bound to an interface that does not exist | The scenario is opened and start is pressed | It loads with the binding flagged, the start is refused and the missing interface is named |
| AC-24 | MON-9 | The bus view is open on the tab for vcan1 | The Wireshark button is pressed | The clipboard holds exactly: sudo wireshark -k -i vcan1 |
| AC-25 | IF-12, IF-13 | Two adapters pinned as bus-a and bus-b, with one equipment bound to bus-a | The adapters' kernel names are exchanged, the service is restarted and the scenario is run | The equipment's frames leave the same physical adapter as before. Run in tests with a simulated adapter identity, and by hand with two real adapters |
| AC-26 | IF-14 | A scenario bound to a pinned name | The pinned name is renamed on the Interfaces page | The scenario shows the new name and still runs on the same adapter |

Hardware-only checks, done by hand on the real bus: bitrate setting through netlink on a real adapter, USB serial and port pinning, bus-off recovery, and timing under real bus load.

Status at v0.2: every check except AC-21 and AC-24 is automated, in `internal/store`, `internal/engine` and `internal/api`. They pass on the in-memory simulator on macOS and on real SocketCAN `vcan` interfaces in a Fedora 45 VM (`make test-vcan`). AC-12 waits 3 s instead of 30 s. AC-21 is covered by a store unit test that restarts against the same data directory. AC-24 (the clipboard) needs a real browser and has been checked by hand only.

## 9. Decisions, assumptions and limitations

Section 9.1 records the design decisions behind this specification. Section 9.2 lists assumptions that the design depends on; each is cheap to revisit now and expensive to change later, so contributors proposing changes in these areas should read them first.

### 9.1 Design decisions

| ID | Decision | Consequence |
| --- | --- | --- |
| D1 | Node ID placement differs per equipment, and not every equipment uses 29-bit identifiers. | Placement is set per equipment by shift and width, each message opts in, and frame format is per message. A message that does not fit the scheme writes its full identifier. Open: no protocol is yet known that places the node ID differently per message within one equipment, or carries it in the payload. |
| D2 | Definitions are YAML files, one per equipment and one per scenario. No database. | Every file is validated against a strict schema on load. See 4.5 and 4.6. |
| D3 | CANdy manages interfaces itself, with network admin rights: it detects them, sets bitrates and takes them down and up from the UI. | See IF-6 to IF-11 and NF-8. |
| D4 | A run keeps transmitting when every browser closes. After a service restart or reboot nothing transmits until an operator starts a run. | See RUN-11 and RUN-12. |
| D5 | Each adapter is pinned to a stable name by serial number, or by USB port when it has no unique serial. | See 4.8 and IF-12 to IF-15. |
| D6 | Go back end and React with TypeScript front end, shipped as one binary. | See 3.2. |
| D7 | One RPM for the latest stable Fedora release on x86-64. RHEL and ARM are not packaging targets, although the static binary runs on them. | The RPM is rebuilt and retested when a new Fedora release comes out, including a check that the adapter drivers load on its kernel. |
| D8 | Classic CAN only. CAN FD and bit rate switching are not transmitted. Equipment carries a free-text protocol label instead (CANopen, CAN Custom and so on). | See 4.2 and 4.6. Received FD frames are still displayed. |

### 9.2 Assumptions

| ID | Assumption | Why it deserves a second look |
| --- | --- | --- |
| A1 | Payloads are static. No counters, checksums or timestamps. | This held for the equipment CANdy was first built for, and that evidence covers those devices only. A receiver that checks an alive counter cannot be stubbed, and adding computed bytes to the static-byte model is a redesign of section 4.3. |
| A2 | No reactive messages. Everything is timed or operator triggered. | Same reasoning. Any device that expects a reply to a request cannot be stubbed. |
| A3 | Options are whole bytes. | Proprietary protocols commonly pack several fields into one byte or spread one value across two. With byte-level options, a byte holding two 4-bit fields needs every combination listed by hand. |
| A4 | One run at a time for the whole box. | Simplest model. It prevents two people running separate scenarios on separate interfaces. |
| A5 | One instance of an equipment per scenario. | It is the reason node ID lives on the equipment and not the scenario. |
| A6 | At least four interfaces in use at once (IF-2). | A working figure, not a measured limit. |
| A7 | Timing and load targets in section 7, except the 50 ms interval. | Working figures, not measured limits. |
| A8 | No authentication. | See the note under NF-9. |
| A9 | Received frames are never decoded. | Hex is enough for the intended use, but it means cycle-time and presence checks are the only verification CANdy offers. |

### 9.3 Convenience features

Beyond the core requirements, v1 includes: pause and resume of individual messages (RUN-4), reset to saved values (RUN-9), identifier filters in the bus view (MON-5), duplicate for equipment and scenarios (EQ-1, SC-1), stale-save refusal (MU-4), and resend history in the raw send box.

### 9.4 Technical risk

**Retired.** The in-house layer was built straight away instead of `go-canbus`: raw CAN sockets through `golang.org/x/sys/unix`, and rtnetlink for interface listing, bitrate and up/down. On `vcan` it proved send and receive, interface control and timer-driven cyclic sends that hold NF-1. What remains for the real adapter is the stage 8 hand check: bitrate setting through netlink, and USB identity for pinning.

## 10. Build order

Each stage ends with passing acceptance checks, so the tool is usable from stage 3 onward and nothing is built on an untested layer.

1. **Spike.** Retire the risk in 9.4: CAN send and receive, interface control and cyclic timing on `vcan`. No acceptance check; the output is a yes or no.
2. **Data model and store.** Schemas, YAML load and save, validation. Unit tests for every rule in 4.6. Passes AC-14.
3. **CAN layer and engine, no UI.** Start, stop, runtime update, on-demand and raw send, driven from tests. Passes AC-1 to AC-9.
4. **API and Run section.** HTTP endpoints, WebSocket state push, transmit panel and raw send box. Scenarios are hand-written YAML at this stage. Passes AC-11 to AC-13.
5. **Receive path and bus view.** Readers, per-ID statistics, grouped tables, raw trace. Passes AC-10 and AC-16.
6. **Equipment and scenario editors.** The React forms. Passes AC-15.
7. **Deployment.** systemd unit with its capabilities, then the RPM build. Tested by installing, upgrading and removing on a clean machine of the target distribution.
8. **Hardware validation.** The hand checks listed under section 8, on the real bus.

Stage 4 before stage 6 is deliberate: hand-editing YAML is tolerable for a week, and it puts the tool on a real bus before any effort goes into forms.

**Status at v0.2.** Stages 1 to 6 are done and their acceptance checks pass. Stage 7 is half done: the systemd unit and a repeatable RPM build exist (`make rpm`), but install, upgrade and removal on a clean x86-64 Fedora machine are not yet tested. Stage 8 has not started.

## 11. Revision history and implementation notes

### 11.1 Changes from v0.1 to v0.2

| Area | v0.1 | v0.2 |
| --- | --- | --- |
| Frames | Classic CAN and CAN FD, with BRS | Classic CAN only, 0 to 8 bytes. Received FD frames are still displayed. |
| Message fields | `fd`, `brs`, length up to 64 | `fd` and `brs` removed; length 0 to 8. Old keys are ignored on load. |
| Equipment fields | | New optional `protocol`, free text |
| Scenario interfaces | Bitrate, FD on or off, data bitrate | Bitrate only |
| Interfaces UI | Slide-out panel from a header button | A page with its own header tab |
| Name | Candy | CANdy in the UI; `candy` for the binary, package and service |
| Sample data | Equipment C heartbeat of 12 bytes; FD on both interfaces | Every message classic and at most 8 bytes; protocols set |
| CAN library | `go-canbus`, with an in-house fallback | In-house layer over `x/sys/unix` and rtnetlink |
| Layout | Full-width pages | One centered column for header, sidebars and content |

### 11.2 Running CANdy

| Where | How | Bus access |
| --- | --- | --- |
| Developer Mac | `make run`, then http://localhost:8080 | In-memory simulator. `can0` and `can1` behave as if cabled together. Nothing reaches a real bus. |
| Linux VM or box, by hand | `candy -driver socketcan -data <dir>`, with the network admin and raw socket capabilities | Real SocketCAN. A `vxcan` pair (`ip link add can0 type vxcan peer name can1`) acts as two cabled interfaces with no hardware. |
| Target box | `dnf install candy-<version>.x86_64.rpm`; runs as the `candy` systemd service on port 8080 | Real SocketCAN |

The listen address, data directory and driver are set with `-listen`, `-data` and `-driver`, or with `CANDY_LISTEN`, `CANDY_DATA` and `CANDY_DRIVER`. The RPM reads them from `/etc/candy/candy.conf`.

### 11.3 Repository layout

| Path | Contents |
| --- | --- |
| `cmd/candy` | Entry point and flags |
| `internal/can` | CAN layer: SocketCAN and netlink on Linux, the simulator, the per-interface scheduler |
| `internal/store` | YAML store, validation, sample data |
| `internal/engine` | Run state, pinned names, statistics |
| `internal/api` | HTTP endpoints and the WebSocket hub |
| `api/openapi.yaml` | The API contract |
| `web/` | React front end, built into `web/dist` and embedded in the binary |
| `packaging/`, `scripts/build-rpm.sh` | systemd unit, configuration, RPM spec, purge script, RPM build |

`make test` runs every check on the simulator. `make test-vcan` runs the same checks against real `vcan` interfaces on Linux.
