module piko.sh/asmast/cmd/asmast-fuzz

go 1.27.0

require (
	github.com/stretchr/testify v1.12.1
	go.uber.org/goleak v1.3.0
	piko.sh/asmast v0.0.0
	piko.sh/fuzzkit v0.1.0
	piko.sh/safeconv v0.1.0
	piko.sh/safedisk v0.3.0
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

replace piko.sh/asmast => ../..
