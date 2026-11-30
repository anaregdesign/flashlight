module github.com/anaregdesign/flashlight/server

go 1.26.0

require (
	connectrpc.com/connect v1.21.1
	github.com/anaregdesign/flashlight/pb v0.0.0
	github.com/anaregdesign/tarp v0.17.0
)

require google.golang.org/protobuf v1.36.12 // indirect

replace github.com/anaregdesign/flashlight/pb => ../pb
