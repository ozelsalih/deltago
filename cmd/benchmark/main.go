// Command benchmark is a CLI tool for testing Delta PLC communication.
package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ozelsalih/deltago/pkg/delta"
)

// reorderArgsForFlags moves leading positional args (address, count) to the end of
// os.Args so that flag.Parse() sees all flags. Otherwise "D0 1 --port COM4" would
// stop at "D0" and --port would be ignored (default COM3 used).
func reorderArgsForFlags() {
	args := os.Args[1:]
	var positionals []string
	var flagPart []string
	i := 0
	for i < len(args) {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flagPart = append(flagPart, a)
			// flag value (e.g. COM4 for -port COM4)
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				flagPart = append(flagPart, args[i+1])
				i++
			}
			i++
			continue
		}
		positionals = append(positionals, a)
		i++
	}
	newArgs := append(append([]string{os.Args[0]}, flagPart...), positionals...)
	os.Args = newArgs
}

func main() {
	reorderArgsForFlags()

	protocol := flag.String("protocol", "ascii", "ascii|rtu|tcp")
	port := flag.String("port", "COM3", "Serial port (e.g. COM3, /dev/ttyUSB0)")
	baudrate := flag.Int("baudrate", 9600, "Baud rate")
	unitID := flag.Int("unit-id", 1, "Modbus unit ID (0-31)")
	host := flag.String("host", "127.0.0.1", "TCP host (for protocol=tcp)")
	tcpPort := flag.Int("tcp-port", 502, "TCP port (for protocol=tcp)")
	durationSec := flag.Int("duration", 10, "Benchmark duration in seconds (0 = until Ctrl+C)")
	flag.Parse()

	args := flag.Args()
	if len(args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <address> <count> [flags]\n  e.g. %s D100 10 --port COM4 --protocol ascii\n", os.Args[0], os.Args[0])
		os.Exit(1)
	}
	address := args[0]
	count, err := strconv.Atoi(args[1])
	if err != nil || count <= 0 {
		fmt.Fprintf(os.Stderr, "count must be a positive integer\n")
		os.Exit(1)
	}

	var plc *delta.DeltaPLC
	switch *protocol {
	case "ascii":
		cfg := delta.SerialConfig{
			Port:     *port,
			BaudRate: *baudrate,
			DataBits: 7,
			Parity:   "E",
			StopBits: 1,
			Timeout:  time.Second,
		}
		plc, err = delta.NewDeltaPLCASCII(cfg, byte(*unitID))
	case "rtu":
		cfg := delta.SerialConfig{
			Port:     *port,
			BaudRate: *baudrate,
			DataBits: 8,
			Parity:   "N",
			StopBits: 1,
			Timeout:  time.Second,
		}
		plc, err = delta.NewDeltaPLCRTU(cfg, byte(*unitID))
	case "tcp":
		plc, err = delta.NewDeltaPLCTCP(*host, *tcpPort, byte(*unitID), 5*time.Second)
	default:
		fmt.Fprintf(os.Stderr, "invalid protocol %q (ascii|rtu|tcp)\n", *protocol)
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	if err := plc.Open(); err != nil {
		fmt.Fprintf(os.Stderr, "open: %v\n", err)
		os.Exit(1)
	}
	defer plc.Close()

	// Handle Ctrl+C
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	deadline := time.Time{}
	if *durationSec > 0 {
		deadline = time.Now().Add(time.Duration(*durationSec) * time.Second)
	}

	var iterations int
	var errors int
	var loopTimes []float64
	start := time.Now()

	for {
		select {
		case <-stop:
			goto done
		default:
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			goto done
		}

		loopStart := time.Now()
		values, err := plc.WordRead(address, count)
		elapsed := time.Since(loopStart).Seconds()
		loopTimes = append(loopTimes, elapsed)

		if err != nil {
			errors++
			fmt.Fprintf(os.Stderr, "\rerror (iter %d): %v\n", iterations+1, err)
		} else {
			iterations++
			// Display: value(s) | iterations | Hz (running average)
			valueStr := fmt.Sprintf("%v", values)
			if len(valueStr) > 40 {
				valueStr = valueStr[:37] + "..."
			}
			elapsedSoFar := time.Since(start).Seconds()
			rate := 0.0
			if elapsedSoFar > 0 {
				rate = float64(iterations) / elapsedSoFar
			}
			fmt.Printf("\r%s | %d iter | %.1f Hz    ", valueStr, iterations, rate)
		}
	}

done:
	elapsedTotal := time.Since(start).Seconds()
	fmt.Println()

	if len(loopTimes) == 0 && errors > 0 {
		fmt.Println("No successful reads (e.g. timeout - is the PLC connected?).")
		os.Exit(1)
	}

	// Summary
	fmt.Println("--- Summary ---")
	fmt.Printf("Total iterations: %d\n", iterations)
	fmt.Printf("Errors:          %d\n", errors)
	fmt.Printf("Duration:        %.2f s\n", elapsedTotal)
	if iterations > 0 {
		fmt.Printf("Avg rate:        %.2f Hz\n", float64(iterations)/elapsedTotal)
	}
	if len(loopTimes) > 0 {
		var sum, min, max float64
		min = loopTimes[0]
		max = loopTimes[0]
		for _, t := range loopTimes {
			sum += t
			if t < min {
				min = t
			}
			if t > max {
				max = t
			}
		}
		avg := sum / float64(len(loopTimes))
		var variance float64
		for _, t := range loopTimes {
			variance += (t - avg) * (t - avg)
		}
		variance /= float64(len(loopTimes))
		stddev := math.Sqrt(variance)
		fmt.Printf("Loop time (s):   min=%.4f avg=%.4f max=%.4f stddev=%.4f\n", min, avg, max, stddev)
	}
}
