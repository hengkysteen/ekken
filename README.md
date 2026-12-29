<div align="center">
  <h1>
    <img src="ui/public/favicon.svg" alt="Ekken Logo" width="84" />
    <br />
    Ekken
  </h1>
  <p>
    <em>Efficient Knowledge Kinetic Execution Node</em><br />
    <sub>Inspired by <strong>Ekkenshiki (謁見式)</strong> — a formal audience.</sub>
  </p>

  <p>
    <a href="https://github.com/hengkysteen/ekken/releases">
      <img src="https://img.shields.io/github/v/release/hengkysteen/ekken?include_prereleases&style=flat-square" alt="Release" />
    </a>
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26" />
    <img src="https://img.shields.io/badge/Vue-3-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue 3" />
    <a href="LICENSE">
      <img src="https://img.shields.io/badge/License-Apache--2.0-blue?style=flat-square" alt="Apache 2.0 License" />
    </a>
  </p>

  <p>
    <strong>Ekken</strong> is a local-first <strong>Workflow Platform</strong> built with <strong>Go</strong> and <strong>Vue</strong> — designed for high-concurrency execution with minimal overhead.<br />
    Potato-friendly 🥔, no cloud bullshit, no data sneaking.
  </p>
</div>

<br />

<div align="center">
  <img src="assets/screenshots/1-split.png" alt="Ekken Workflow Editor — Light & Dark Mode" width="100%" />
</div>

---

## Goal & Roadmap

Bridge the gap between **manual precision** and **autonomous intelligence**. Most automation tools are either too rigid or too unpredictable. Ekken aims to be neither.

- [x] **Single Binary:** No external dependencies. Lightweight, fast, stays out of your way.
- [x] **Full Control:** A purpose-built editor for those who know exactly what they want.
- [x] **Plugin Hub:** Remote fetching and management of curated, verified nodes.
- [ ] **Assistant as Engineer:** Describe the chore, review the generated proposal, approve to save — then run it.
  - [x] Searches and stitches internal nodes.
  - [ ] **True Agnostic:** Swap providers or models freely — tool-call normalization across providers, no lost context.
  - [ ] Fetches from Plugin Hub when needed.
  - [ ] Synthesizes new nodes on-the-fly when the library falls short. 🙂‍↕️

---

## Built-in Nodes

Ekken comes packed with a growing library of built-in nodes covering triggers, flow control, HTTP/messaging, browser automation, system utilities, data transforms, and media processing — and keeps expanding over time.

Need even more? Install external node plugins directly from the **Plugin Hub**.

---

## Quick Start

### Run Prebuilt Binary

1. Download the binary for your OS from [GitHub Releases](https://github.com/hengkysteen/ekken/releases).
2. Run it:
   ```bash
   ./ekken
   ```
3. Open `http://localhost:11245` in your browser.

### Build from Source

Requires **Go 1.26+** and **Node.js 22+**.

```bash
git clone https://github.com/hengkysteen/ekken.git
cd ekken
make build
./dist/ekken
```

---

## Documentation

- [Documentation](docs/index.md)
- [Quick Start](docs/quick_start.md)

---

## License

Licensed under the [Apache License 2.0](LICENSE).

---

> Alpha MVP is here. Slow development, steady progress.  