# External AFS protocol

The protobuf contract is copied from `neutree-ai/agent-platform`,
`control-plane/proto/afs.proto`, commit
`21a74767b29e61eec7f430d1ac76b4b4ffdad9e8` (Apache-2.0; see LICENSE).
The local change adds a Go package option; wire numbers and RPC names are kept.

Run `make pb-afs` with protoc, protoc-gen-go and protoc-gen-go-grpc on PATH.
Generated files live in `hertz_gen/external/afs/` and must not be edited manually.
This protocol belongs to the external controller/FUSE provider; it is excluded
from Hertz's HTTP service generation.
