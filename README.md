# deltago

Go library for Delta DVP PLCs. It speaks Modbus ASCII, RTU, and TCP, and takes Delta device names (`D100`, `Y0`, `X10`) instead of raw Modbus addresses.

```
go get github.com/ozelsalih/deltago
```

Import `github.com/ozelsalih/deltago/pkg/delta`. Go 1.22 or newer. Serial ports use [`go.bug.st/serial`](https://github.com/bugst/go-serial).

One `DeltaPLC` is one connection. Requests on that connection run one at a time, so several goroutines may share it.

## Open a connection

ASCII defaults to 9600 7E1, timeout 1s. That is the usual DVP serial setting.

```go
plc, err := delta.NewDeltaPLCASCII(delta.SerialConfig{
    Port: "/dev/ttyUSB0", // "COM3" on Windows
}, 1)
if err != nil {
    log.Fatal(err)
}
if err := plc.Open(); err != nil {
    log.Fatal(err)
}
defer plc.Close()
```

RTU defaults to 9600 8N1, timeout 1s.

```go
plc, err := delta.NewDeltaPLCRTU(delta.SerialConfig{
    Port:     "/dev/ttyUSB0",
    BaudRate: 9600,
}, 1)
```

TCP defaults to port 502 and a 10s dial timeout. `unitID` is the station number in the MBAP header (1–31; 0 is broadcast and gets no reply).

```go
plc, err := delta.NewDeltaPLCTCP("192.168.1.5", 502, 1, 2*time.Second)
```

`Open` is a no-op if the port or socket is already open.

## Read and write

Addresses are strings. `X` and `Y` indices are octal, same as in ISPSoft / WPLSoft: `X10` is octal 10 (decimal 8), not decimal 10.

```go
words, err := plc.WordRead("D100", 4)          // four uint16
err = plc.WordWrite("D200", []uint16{1, 2})

vals, err := plc.DwordRead("D1000", 1)         // low word at the lower address
err = plc.DwordWrite("D1000", []uint32{0x12345678})

contacts, err := plc.ReadCoils("M0", 16)       // S, Y, M, T, C
inputs, err := plc.ReadInputs("X0", 8)         // X
err = plc.WriteCoil("Y0", true)
err = plc.WriteCoils("M100", []bool{true, false, true})

id, err := plc.ReportSlaveID()                 // function 0x11
```

`T` and `C` use one Modbus number for two different things. `ReadCoils("T0")` is the contact (function 0x01). `WordRead("T0")` is the present value (function 0x03). C200–C255 present values are 32-bit; read them with `DwordRead`.

Reads and writes longer than a single DVP request are split. A span that crosses `D4095`/`D4096` or `M1535`/`M1536` is split there too: those Modbus addresses are not next to each other. A 32-bit value sitting on `D4095` is transferred as two word requests.

| Call | Chunk |
| --- | --- |
| `WordRead` | 18 registers |
| `WordWrite` | 16 registers (a single register uses function 0x06) |
| `DwordRead` | 9 values |
| `DwordWrite` | 8 values |
| `ReadCoils`, `ReadInputs`, `WriteCoils` | 255 coils |

A failed chunk returns that error and stops. Earlier chunks in the same call have already been written.

## Address map

`ParseDeltaAddress` applies this table. Anything else returns `ErrInvalidAddress`.

| Device | Index | Modbus address |
| --- | --- | --- |
| S | 0–1023 | `0x0000 + n` |
| X | 0–377 octal | `0x0400 + n` |
| Y | 0–377 octal | `0x0500 + n` |
| T | 0–255 | `0x0600 + n` |
| M | 0–1535 | `0x0800 + n` |
| M | 1536–4095 | `0xB000 + (n - 1536)` |
| C | 0–255 | `0x0E00 + n` |
| D | 0–4095 | `0x1000 + n` |
| D | 4096–9999 | `0x9000 + (n - 4096)` |

## Errors

Sentinel errors are in `errors.go`. Check them with `errors.Is`.

| Error | When |
| --- | --- |
| `ErrTimeout` | No bytes before the read timeout, or a TCP dial/read deadline |
| `ErrChecksum` | ASCII LRC or RTU CRC does not match |
| `ErrIllegalCommand` | Exception 0x01 |
| `ErrIllegalAddress` | Exception 0x02 |
| `ErrIllegalValue` | Exception 0x03 |
| `ErrDeltaChecksum` | Exception 0x07 |
| `ErrInvalidAddress` | Device name could not be parsed |
| `ErrPortClosed` | Read or write on a closed port |
| `ErrProtocol` | Framing, length, or any other exception |

`errors.As` to `*ExceptionError` gives the exception code. The error text is still `exception 0xNN: ...`.

## Function codes

| Code | Method |
| --- | --- |
| 0x01 | `ReadCoils` |
| 0x02 | `ReadInputs` |
| 0x03 | `WordRead`, `DwordRead` |
| 0x05 | `WriteCoil` |
| 0x06 | `WordWrite` of one register |
| 0x0F | `WriteCoils` |
| 0x10 | `WordWrite` of more than one, `DwordWrite` |
| 0x11 | `ReportSlaveID` |

TCP PDUs do not include the unit id. It is only in the MBAP header. ASCII and RTU put it in the payload.

## Benchmark

`cmd/benchmark` loops a read and prints the rate. It runs until `--duration` seconds, or until Ctrl+C when `--duration` is 0.

```
go run ./cmd/benchmark D100 10 --protocol ascii --port /dev/ttyUSB0 --baudrate 9600 --unit-id 1
go run ./cmd/benchmark D100 10 --protocol tcp --host 192.168.1.5 --tcp-port 502
```
