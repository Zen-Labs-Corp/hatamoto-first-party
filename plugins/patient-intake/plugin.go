// Command patient-intake is a Hatamoto plugin. Pre-visit forms with consent and a typed signature: form builder, answers encrypted at rest, named readers, retention per form and a link in booking emails.
//
// Keep the logic in plain Go and the //go:wasmexport lines in
// exports_wasip1.go, so everything but the exports builds and tests on the host.
package main
