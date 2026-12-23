package utils

import (
	"bufio"
	"fmt"
	"net/netip"
	"os"
	"slices"
)

// PrintMerged prints the fewest CIDRs that cover exactly the same addresses as items.
func PrintMerged[T any](items []T, cidr func(T) string) error {
	if len(items) == 0 {
		fmt.Fprintln(os.Stderr, "No IP ranges to display.")
		return nil
	}

	cidrs := make([]string, 0, len(items))
	for _, item := range items {
		cidrs = append(cidrs, cidr(item))
	}
	merged, err := mergeCIDRs(cidrs)
	if err != nil {
		return err
	}
	Debugf("merge: %d ranges into %d", len(cidrs), len(merged))

	w := bufio.NewWriter(os.Stdout)
	for _, prefix := range merged {
		_, _ = fmt.Fprintln(w, prefix)
	}
	return FlushOutput(w)
}

func mergeCIDRs(cidrs []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for i, cidr := range cidrs {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, fmt.Errorf("merge range %d: %w", i+1, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	// Sorted order puts a range directly before the ranges it contains.
	slices.SortFunc(prefixes, netip.Prefix.Compare)

	var merged []netip.Prefix
	for _, prefix := range prefixes {
		if n := len(merged); n > 0 && merged[n-1].Contains(prefix.Addr()) {
			continue
		}
		merged = append(merged, prefix)
		for n := len(merged); n > 1; n = len(merged) {
			joined, ok := joinHalves(merged[n-2], merged[n-1])
			if !ok {
				break
			}
			merged = append(merged[:n-2], joined)
		}
	}
	return merged, nil
}

// joinHalves returns the parent range when a and b are its two halves.
// a and b must not overlap.
func joinHalves(a, b netip.Prefix) (netip.Prefix, bool) {
	if a.Bits() != b.Bits() || a.Bits() == 0 {
		return netip.Prefix{}, false
	}
	parent := netip.PrefixFrom(a.Addr(), a.Bits()-1).Masked()
	return parent, parent.Contains(b.Addr())
}
