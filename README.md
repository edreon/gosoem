# gosoem

Go bindings for the SOEM EtherCAT master. The C library is the `soem` submodule ([edreon/SOEM](https://github.com/edreon/SOEM.git), branch `fork-reon-fwtools`). This repo records that submodule commit. It does not contain the SOEM sources.

## Add it to a program

From the program repository:

```
git submodule add -b main https://github.com/edreon/gosoem.git gosoem
git submodule update --init --recursive
```

`--recursive` checks out SOEM. In that program's `go.mod`:

```
require gosoem v0.0.0

replace gosoem => ./gosoem
```

Import path is `gosoem`.

## Build the C library

Run one of these from the `gosoem` directory after the submodule init above.

| Host | Command | Installs to |
|------|---------|-------------|
| Windows | `build_soem.bat` | `soem/install_windows` |
| Linux | `./build_soem.sh` | `soem/install_linux` |
| Windows, for a Raspberry Pi | `build_soem_linux.bat` | `soem/install_linux` |

`build_soem.bat` and `build_soem_linux.bat` need Zig on `PATH`. `build_soem.bat` also needs Ninja. The Windows and Linux install directories are build output and are not committed.
