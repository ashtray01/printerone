module github.com/ashtray01/printerone/legacy/xp

// Only for module-mode development. build-xp.ps1 uses Go 1.10.8 in GOPATH mode.
go 1.26.1

require github.com/ashtray01/printerone v0.0.0

replace github.com/ashtray01/printerone => ../..
