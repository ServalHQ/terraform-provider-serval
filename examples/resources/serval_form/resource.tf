# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_form" "example_form" {
  content      = <<EOT
import { view, field, Form } from "serval/forms";

export const main = view({
  fn: () => {
    const [details, Details] = field.text("details", { label: "Request details" });
    return <Form><Details required /></Form>;
  },
});
EOT
  name         = "Request details"
  publish      = false
  workspace_id = "00000000-0000-4000-8000-000000000001"
}
