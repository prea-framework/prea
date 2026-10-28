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

// names derives every form of a valid name: the package, the type, the
// table and the route.
func names(name string) templateData {
	var words []string
	for part := range strings.SplitSeq(name, "_") {
		words = append(words, strings.Split(snakeCase(part), "_")...)
	}
	var camel strings.Builder
	for _, w := range words {
		if initialisms[w] {
			camel.WriteString(strings.ToUpper(w))
		} else {
			camel.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return templateData{
		Pkg:       strings.Join(words, ""),
		Name:      camel.String(),
		Table:     strings.Join(words, "_"),
		Route:     strings.Join(words, "-"),
		Framework: frameworkModule,
	}
}

// initialisms keep one case in Go names: APIKey, UserID, HTTPLog.
var initialisms = map[string]bool{
	"acl": true, "api": true, "ascii": true, "cpu": true, "css": true, "dns": true,
	"eof": true, "html": true, "http": true, "https": true, "id": true, "ip": true,
	"json": true, "jwt": true, "rpc": true, "sla": true, "smtp": true, "sql": true,
	"ssh": true, "tcp": true, "tls": true, "ttl": true, "udp": true, "ui": true,
	"uid": true, "uri": true, "url": true, "utf": true, "uuid": true, "xml": true,
}

// snakeCase splits camel case like the database module does:
// OrderItem -> order_item, HTTPCode -> http_code.
func snakeCase(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) && i > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
