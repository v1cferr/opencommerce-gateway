package sitemap

// Passes says whether an address gets past the cheap filter.
func Passes(terms []string, address string) bool { return hasAll(address, terms) }

// Words is the text that an address is compared by.
func Words(address string) string { return words(address) }
