<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.png">
    <img src="assets/banner-light.png" alt="supersand" width="600">
  </picture>
</p>
A lightweight Linux sandbox runtime built from scratch in Go. Supersand runs both sandboxes and pods as KVM microVMs, with file and network I/O handled by VirtIO, and a small Linux kernel sitting on top of KVM for an extra layer of isolation. A legacy namespace-based jailer (`process/container`) is kept as an additional protection layer.

Supersand exposes a QUIC-based API for clients to run commands remotely. Both **Sandbox** and **Pod** are microKVMs — there is no container-based execution.

> [!WARNING]
> **Early Stage Development**: Supersand is actively evolving. Not recommended for production use yet.

---

## Architecture

Both workload types run inside KVM:

```
Guest (small Linux kernel)
    └─ VirtIO: file I/O, network I/O
    └─ KVM
        └─ Host kernel
```

- **KVM** provides the VM boundary for every sandbox and pod.
- **VirtIO** handles disk and network I/O between guest and host.
- **process/container** is the legacy namespace jailer, preserved as an extra jail inside the KVM path.
- **store/** is the key-value backing store (WAL, bloom filter, LFU cache) used for session and snapshot state.
- **server/** exposes the QUIC API for remote command execution.

---

## Features

- KVM-based sandbox creation (microVM)
- KVM-based pod creation (microVM — not a container)
- VirtIO for file and network I/O
- Small guest Linux kernel on top of KVM for added isolation
- Legacy namespace jailer as an extra protection layer
- First-session snapshot and restore
- QUIC-based API to run commands from any client

---

## Build

```bash
make build
```

Requires Go 1.27+. Running KVM sandboxes requires root and `/dev/kvm` access.

---

## Project Layout

```
supersand/
├── main.go                 # Entrypoint
├── makefile                # Build targets
├── go.mod / go.sum         # Go module
├── proto/                  # Protobuf schemas
├── model/                  # Generated protobuf code
├── store/                  # Key-value store (WAL, bloom filter, LFU cache)
├── process/
│   ├── kvm/                # KVM microVM execution (sandbox and pod path)
│   └── container/          # Legacy namespace jailer
├── healper/                # Utilities (banner, RAM calc)
├── server/                 # QUIC API stub
├── menager/                # Manager stub
├── commands/               # Command stubs
└── assets/                 # Logo and images
```

---

**Built with ❤️ for container and virtualization enthusiasts.**
