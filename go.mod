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
	github.com/godbus/dbus/v5 v5.2.4
	github.com/rivo/uniseg v0.4.7
	github.com/yuin/goldmark v1.7.8
	golang.org/x/image v0.15.0
	golang.org/x/sys v0.27.0
)

require golang.org/x/text v0.14.0 // indirect
