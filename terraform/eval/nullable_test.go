package eval

import (
	"fmt"
	"testing"
	"testing/fstest"
)

// A null passed to a variable declared nullable = false takes the variable's
// default, as Terraform does; a nullable variable keeps the null.
func TestNullPassedToANonNullableVariableTakesTheDefault(t *testing.T) {
	fsys := fstest.MapFS{
		"env/main.tf": {Data: []byte(`
variable "timeout" {
  type    = number
  default = null
}

variable "name" {
  type     = string
  default  = "from-default"
  nullable = false
}

module "fn" {
  source  = "../mod"
  timeout = var.timeout
  memory  = null
  label   = null
}

resource "aws_sqs_queue" "root" {
  name = var.name
}
`)},
		"env/terraform.tfvars": {Data: []byte("name = null\n")},
		"mod/main.tf": {Data: []byte(`
variable "timeout" {
  type     = number
  default  = 900
  nullable = false
}

variable "memory" {
  type     = number
  default  = 512
  nullable = false
}

variable "label" {
  type    = string
  default = "kept-nullable"
}

resource "aws_lambda_function" "fn" {
  function_name = "fn"
  timeout       = var.timeout
  memory_size   = var.memory
  description   = var.label
}
`)},
	}
	ev, err := EvaluateFS(fsys, "env", Options{})
	if err != nil {
		t.Fatal(err)
	}
	attrs := map[string]map[string]any{}
	for _, r := range ev.Resources {
		attrs[r.Address] = r.Attrs
	}
	fn := attrs["module.fn.aws_lambda_function.fn"]
	if got := fmt.Sprint(fn["timeout"]); got != "900" {
		t.Errorf("timeout = %#v, want the default 900 (the caller passed a variable that is null)", fn["timeout"])
	}
	if got := fmt.Sprint(fn["memory_size"]); got != "512" {
		t.Errorf("memory_size = %#v, want the default 512 (the caller passed null)", fn["memory_size"])
	}
	if v, ok := fn["description"]; ok && v != nil {
		t.Errorf("description = %#v, want null (the variable is nullable, so the null is kept)", v)
	}
	if got := attrs["aws_sqs_queue.root"]["name"]; got != "from-default" {
		t.Errorf("root name = %#v, want the default (terraform.tfvars set null on a non-nullable variable)", got)
	}
}
