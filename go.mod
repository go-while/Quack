module github.com/QuackEditor/Quack

go 1.26.0

toolchain go1.27.5

// Keep treating Windows junctions as links. Project identity, search,
// duplicate and trash depend on it.
godebug (
	winreadlinkvolume=0
	winsymlink=0
)

require (
	github.com/dop251/goja v0.0.0-20261224144934-61795315d335
	github.com/evanw/esbuild v0.28.2
	github.com/godbus/dbus/v5 v5.2.4
	github.com/rivo/uniseg v0.4.7
	github.com/yuin/goldmark v1.7.8
	golang.org/x/image v0.15.0
	golang.org/x/sys v0.27.0
)

require (
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	golang.org/x/text v0.43.0 // indirect
)
