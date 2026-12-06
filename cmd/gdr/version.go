package main

// version è la versione dell'app secondo il Semantic Versioning
// (https://semver.org/lang/it/); le modifiche sono in CHANGELOG.md.
// Tra un rilascio e l'altro porta il suffisso "-dev" della versione in
// preparazione. Si può impostare in compilazione con
//
//	go build -ldflags "-X main.version=0.3.0" ./cmd/gdr
var version = "0.3.0-dev"
