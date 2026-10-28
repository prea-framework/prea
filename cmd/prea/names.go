package main

import (
	"regexp"
	"strings"
	"unicode"
)

// validName takes words of letters, in camel case or joined by "_":
// OrderItem, orderItem, order_item. Digits are not allowed.
var validName = regexp.MustCompile(`^[a-zA-Z]+(_[a-zA-Z]+)*$`)

// validNameHint tells the user what [validName] accepts.
const validNameHint = "use letters, in camel case or separated by _ (OrderItem, order_item)"

// initialisms keep one case in Go names: APIKey, UserID, HTTPLog.
var initialisms = map[string]bool{
	"acl": true, "api": true, "ascii": true, "cpu": true, "css": true, "dns": true,
	"eof": true, "html": true, "http": true, "https": true, "id": true, "ip": true,
	"json": true, "jwt": true, "rpc": true, "sla": true, "smtp": true, "sql": true,
	"ssh": true, "tcp": true, "tls": true, "ttl": true, "udp": true, "ui": true,
	"uid": true, "uri": true, "url": true, "utf": true, "uuid": true, "xml": true,
}

// names derives every form of a valid name: the package, the type, the
// table and the route.
func names(name string) templateData {
	words := splitWords(name)

	return templateData{
		Pkg:       strings.Join(words, ""),
		Name:      camelCase(words),
		Table:     strings.Join(words, "_"),
		Route:     strings.Join(words, "-"),
		Framework: frameworkModule,
	}
}

// splitWords splits a valid name into lower case words, at each "_" and at
// each camel case boundary: order_item and OrderItem both give [order item].
func splitWords(name string) []string {
	var words []string

	for part := range strings.SplitSeq(name, "_") {
		words = append(words, strings.Split(snakeCase(part), "_")...)
	}

	return words
}

// camelCase joins lower case words into a Go name: [user id] -> UserID.
func camelCase(words []string) string {
	var b strings.Builder

	for _, w := range words {
		b.WriteString(capitalize(w))
	}

	return b.String()
}

// capitalize returns a lower case word with its first letter in upper
// case, or all of it in upper case if it is an initialism.
func capitalize(word string) string {
	if initialisms[word] {
		return strings.ToUpper(word)
	}

	return strings.ToUpper(word[:1]) + word[1:]
}

// snakeCase splits camel case like the database module does:
// OrderItem -> order_item, HTTPCode -> http_code.
func snakeCase(name string) string {
	runes := []rune(name)
	var b strings.Builder

	for i, r := range runes {
		if wordStartsAt(runes, i) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}

	return b.String()
}

// wordStartsAt reports whether a new word starts at runes[i], an upper case
// letter that follows a lower case one (orderItem), or that ends an acronym
// and is followed by a lower case one (HTTPCode).
func wordStartsAt(runes []rune, i int) bool {
	if i == 0 || !unicode.IsUpper(runes[i]) {
		return false
	}

	prev := runes[i-1]
	nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])

	return unicode.IsLower(prev) || unicode.IsUpper(prev) && nextLower
}
