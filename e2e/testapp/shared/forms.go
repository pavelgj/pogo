package shared

import (
	"fmt"

	"github.com/pavelgj/pogo/ui"
)

// FormsPage covers controlled form elements and submit handling.
func FormsPage(c *ui.Ctx, _ struct{}) ui.Node {
	name, setName := c.UseState("")
	bio, setBio := c.UseState("")
	color, setColor := c.UseState("red")
	agree, setAgree := c.UseState(false)
	result, setResult := c.UseState("")

	submit := func() {
		setResult(fmt.Sprintf("name=%s bio=%s color=%s agree=%t", name, bio, color, agree))
	}

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Forms")),
		ui.Form(ui.Data("testid", "form"), ui.OnSubmit(submit),
			ui.Input(ui.Data("testid", "name"), ui.Type("text"), ui.Value(name), ui.OnInput(setName)),
			ui.TextArea(ui.Data("testid", "bio"), ui.Value(bio), ui.OnInput(setBio)),
			ui.Select(ui.Data("testid", "color"), ui.Value(color), ui.OnChange(setColor),
				ui.Option(ui.Value("red"), ui.Text("Red")),
				ui.El("optgroup", ui.Attr("label", "Cool"),
					ui.Option(ui.Value("green"), ui.Text("Green")),
					ui.Option(ui.Value("blue"), ui.Text("Blue")),
				),
			),
			ui.Label(
				ui.Input(ui.Data("testid", "agree"), ui.Type("checkbox"), ui.Checked(agree), ui.OnCheck(setAgree)),
				ui.Text(" I agree"),
			),
			ui.Button(ui.Data("testid", "submit"), ui.Type("submit"), ui.Text("Submit")),
		),
		ui.If(result != "", ui.P(ui.Data("testid", "form-result"), ui.Text(result))),
	)
}
