package main

import (
	"net/netip"
	"os"
	"slices"
	"strings"
)

func provisionGuestNames(root *os.Root, hostname string) error {
	if err := updateGuestFile(root, "etc/hostname", func(string) string { return hostname + "\n" }); err != nil {
		return err
	}
	return updateGuestFile(root, "etc/hosts", func(data string) string {
		var out strings.Builder
		out.WriteString("127.0.0.1\tlocalhost\n127.0.0.1\t" + hostname + "\n")
		for line := range strings.SplitSeq(data, "\n") {
			line = withoutManagedNames(line, hostname)
			if line != "" {
				out.WriteString(line + "\n")
			}
		}
		return out.String()
	})
}

func withoutManagedNames(line, hostname string) string {
	record, comment, hasComment := strings.Cut(line, "#")
	fields := strings.Fields(record)
	if len(fields) < 2 {
		return line
	}
	addr, err := netip.ParseAddr(fields[0])
	if err != nil || !addr.Is4() {
		return line
	}
	names := slices.DeleteFunc(fields[1:], func(name string) bool {
		return strings.EqualFold(name, "localhost") || strings.EqualFold(name, hostname)
	})
	if len(names) == len(fields)-1 {
		return line
	}
	line = ""
	if len(names) > 0 {
		line = fields[0] + " " + strings.Join(names, " ")
	}
	if hasComment {
		line = strings.TrimSpace(line + " #" + comment)
	}
	return line
}
