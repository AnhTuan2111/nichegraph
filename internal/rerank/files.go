package rerank

import "runtime"

// file is one download: where from, its SHA-256 and size, and, for an archive, the program inside it.
type file struct {
	name   string
	url    string
	sha256 string
	size   int64
	// root is the folder inside the archive that holds llama.cpp's files, empty when they lie at its top.
	root string
	// server is the llama-server program's name among those files; empty for the model.
	server string
}

// serverDir is the folder under Dir that holds the unpacked llama.cpp build.
const serverDir = "llama-b12887"

// The release of llama.cpp the app runs, b12887 of 2026-12-01, CPU builds (MIT). Its llama-server returns
// bge-reranker-v2-m3's raw score, which keepScore in internal/run is set against (issue #58).
const llamaRelease = "https://github.com/ggml-org/llama.cpp/releases/download/b12887/"

// model is bge-reranker-v2-m3 (BAAI, Apache 2.0) in Q8_0 GGUF, from the gpustack repository at a fixed revision; the
// file measured in docs/research/2026-12-05-local-models-for-search.md.
var model = file{
	name: "bge-reranker-v2-m3-Q8_0.gguf",
	url: "https://huggingface.co/gpustack/bge-reranker-v2-m3-GGUF/resolve/" +
		"3093af03b1a635e67b084b1d8c03c5f5e020fd05/bge-reranker-v2-m3-Q8_0.gguf",
	sha256: "a43c7c9b11a4c1517e5bf95151960e1621d1b72f7a493364b01e386cf1aaa1d3",
	size:   635676416,
}

// servers are the llama.cpp builds by platform; a platform without one runs no filter.
var servers = map[string]file{
	"windows/amd64": {
		name:   "llama-b12887-bin-win-cpu-x64.zip",
		url:    llamaRelease + "llama-b12887-bin-win-cpu-x64.zip",
		sha256: "540f7319af587d106f64de930eeb6707d3a32a08b87becfddeb08e6068f47c4e",
		size:   25430120,
		server: "llama-server.exe",
	},
	"linux/amd64": {
		name:   "llama-b12887-bin-ubuntu-x64.tar.gz",
		url:    llamaRelease + "llama-b12887-bin-ubuntu-x64.tar.gz",
		sha256: "f4c45856f2afe0505333cd04893526c506ba76b90a98a32ce56319cfb517b620",
		size:   23611552,
		root:   "llama-b12887",
		server: "llama-server",
	},
}

// platformServer is the build for the running platform.
func platformServer() (file, bool) {
	f, ok := servers[runtime.GOOS+"/"+runtime.GOARCH]

	return f, ok
}
