# TELNET DISK

A retro-styled ext4 filesystem fragmentation analyzer with both CLI and web interfaces.

![Web Interface](https://img.shields.io/badge/style-retro%20terminal-00ff00)

## Features

- **CLI Mode**: Colorful terminal output with ASCII art banner
- **Web Mode**: Glowing green-on-black terminal aesthetic
- Extent visualization showing how files are scattered on disk
- Physical block distribution maps
- Health indicators and fragmentation percentages

## Requirements

- Linux with ext4 filesystem
- `filefrag` command (from e2fsprogs, usually pre-installed)
- Root/sudo access for full filesystem analysis

## Installation

```bash
go build -o telnet-disk .
```

For a fully static binary:
```bash
CGO_ENABLED=0 go build -ldflags="-s -w" -o telnet-disk .
```

## Usage

### CLI Mode

```bash
# Analyze a directory
sudo ./telnet-disk /path/to/dir

# With detailed extent information
sudo ./telnet-disk -d /path/to/dir

# With physical block map
sudo ./telnet-disk -b /path/to/dir

# Show top 20 fragmented files
sudo ./telnet-disk -n 20 /path/to/dir

# Quiet mode (no banner)
sudo ./telnet-disk -q /path/to/dir
```

### Web Mode

```bash
# Start web server on default port 8000
sudo ./telnet-disk -w

# Custom port
sudo ./telnet-disk -w -p 9000
```

Then open http://localhost:8000 in your browser.

## Options

```
-d, --details    Show detailed extent information for files
-b, --blockmap   Show physical block layout visualization
-n <num>         Show top N fragmented files (default: 10)
-q, --quiet      Skip banner
-w, --web        Start web server with visual interface
-p, --port       Web server port (default: 8000)
-h, --help       Show this help
```

## Sample Output

```
╔════════════════════════════════════════════════════════════════╗
║  ████████╗███████╗██╗     ███╗   ██╗███████╗████████╗          ║
║  ╚══██╔══╝██╔════╝██║     ████╗  ██║██╔════╝╚══██╔══╝          ║
║     ██║   █████╗  ██║     ██╔██╗ ██║█████╗     ██║             ║
║            ██████╗ ██╗███████╗██╗  ██╗                         ║
║           [ EXT4 FRAGMENTATION ANALYZER v1.0 ]                 ║
╚════════════════════════════════════════════════════════════════╝

╔══════════════════════════════════════════════════════════════╗
║                    FRAGMENTATION REPORT                       ║
╚══════════════════════════════════════════════════════════════╝

  Fragmentation Level:  16.2%
  Disk Health:          EXCELLENT
```

## How It Works

The tool uses the `filefrag` command to query extent information for files on ext4 filesystems. It parses the output to determine:

- Number of extents per file (more extents = more fragmented)
- Physical block locations
- Logical to physical block mappings

A file with 1 extent is perfectly contiguous. Files with many extents are scattered across the disk.

## Creating Test Fragmentation

ext4 is quite good at avoiding fragmentation. To test, mount with `nodelalloc`:

```bash
# Create a test disk image
dd if=/dev/zero of=test.img bs=1M count=100
mkfs.ext4 -F test.img
sudo mount -o loop,nodelalloc test.img /mnt/test

# Create interleaved files to cause fragmentation
for i in $(seq 1 50); do
    dd if=/dev/urandom of=/mnt/test/file_$i bs=4K count=10 conv=fsync
done
# Delete alternating files
for i in $(seq 2 2 50); do rm /mnt/test/file_$i; done
# Create larger files that span gaps
for i in $(seq 1 10); do
    dd if=/dev/urandom of=/mnt/test/big_$i bs=4K count=30 conv=fsync
done
```

## License

MIT
