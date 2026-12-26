package openai

import "github.com/pandokos/pandokos/internal/modules/llmgateway/family"

// How a refusal names the model of a tool that the provider or a router runs. A tool defined in the input of the
// responses operation has inputPrefix before it. A tool inside a tool is named as the outer one would be.
const (
	ToolModel          = "tools[].model"
	ToolSettingModel   = "tools[].parameters.model"
	ToolSettingsModels = "tools[].parameters.analysis_models"

	inputPrefix = "input[]."
)

// otherModel refuses a body that names another model than "model": a member of OtherModelMembers, or a tool that is
// not the caller's own and has a model. Every occurrence of a member is looked at and null means "not set".
func otherModel(operation string, body []byte, members []family.Member) error {
	if name := family.RouterModelMember(body, members); name != "" {
		return family.OtherModel(name)
	}
	for _, m := range family.MembersNamed(members, "tools") {
		if name := toolsModel(family.NewCursor(body[m.Start:m.End])); name != "" {
			return family.OtherModel(name)
		}
	}
	if operation != OperationResponses {
		return nil
	}
	for _, m := range family.MembersNamed(members, "input") {
		if name := inputModel(family.NewCursor(body[m.Start:m.End])); name != "" {
			return family.OtherModel(inputPrefix + name)
		}
	}
	return nil
}

// inputModel returns how a tool of an item of the input names a model, or "".
func inputModel(c *family.Cursor) string {
	if c.Next() != '[' {
		return ""
	}
	c.Step()
	for {
		switch c.Next() {
		case ']':
			return ""
		case '{':
			c.Step()
			for c.Next() != '}' {
				if !family.SameName(c.Text(), "tools") {
					c.Skip()
				} else if name := toolsModel(c); name != "" {
					return name
				}
			}
			c.Step()
		default:
			c.Skip()
		}
	}
}

// toolsModel reads a list of tools and returns how one of them names a model, or "".
func toolsModel(c *family.Cursor) string {
	if c.Next() != '[' {
		c.Skip()
		return ""
	}
	c.Step()
	var found string
	for c.Next() != ']' {
		if name := toolModel(c); found == "" {
			found = name
		}
	}
	c.Step()
	return found
}

// toolModel reads a tool and returns how it names a model, or "". What a function or a custom tool holds is
// content, and so is a definition without a type. The model of an image tool makes the images and answers nothing.
// The type may come after what it decides about, and a second type hides none.
func toolModel(c *family.Cursor) string {
	if c.Next() != '{' {
		c.Skip()
		return ""
	}
	c.Step()
	var ran, notImages bool // a type of a tool that is not the caller's; one that is not an image tool's
	var own, inside string
	keep := func(to *string, name string) {
		if *to == "" {
			*to = name
		}
	}
	for c.Next() != '}' {
		switch name := c.Text(); {
		case family.SameName(name, "type") && c.Next() == '"':
			switch c.Text() {
			case "function", "custom":
			case "image_generation", "openrouter:image_generation":
				ran = true
			default:
				ran, notImages = true, true
			}
		case family.SameName(name, "model") && c.Next() != 'n':
			keep(&own, ToolModel)
			c.Skip()
		case family.SameName(name, "tools"):
			keep(&inside, toolsModel(c))
		case family.SameName(name, "parameters") && c.Next() == '{':
			c.Step()
			for c.Next() != '}' {
				switch name := c.Text(); {
				case family.SameName(name, "model") && c.Next() != 'n':
					keep(&own, ToolSettingModel)
					c.Skip()
				case family.SameName(name, "analysis_models") && c.Next() != 'n':
					keep(&own, ToolSettingsModels)
					c.Skip()
				case family.SameName(name, "tools"):
					keep(&inside, toolsModel(c))
				default:
					c.Skip()
				}
			}
			c.Step()
		default:
			c.Skip()
		}
	}
	c.Step()
	switch {
	case !ran:
		return ""
	case notImages && own != "":
		return own
	}
	return inside
}
