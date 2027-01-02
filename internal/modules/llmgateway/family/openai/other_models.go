package openai

import (
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// ToolPlaces is the closed list of the places of a request body where a tool may be defined or listed, in the request
// types of the provider. A dot goes into an object and [] into the elements of an array. The places of "input" are of
// the responses operation.
var ToolPlaces = []string{
	"tools[]",
	"tool_choice.tools[]",
	"tool_choice.allowed_tools.tools[]",
	"input[].tools[]",
	"input[].tools.add[].definition",
	"input[].tools.replace[].definition",
}

// How a tool that the provider or a router runs names a model. A refusal names the place of the tool before it. A tool
// inside a tool is named as the outer one would be.
const (
	toolModelMember    = "model"
	toolSettingModel   = "parameters.model"
	toolSettingsModels = "parameters.analysis_models"
	toolSVGModel       = "svg.model"
)

// ToolModels are the members of a tool that name a model.
var ToolModels = []string{toolModelMember, toolSettingModel, toolSettingsModels, toolSVGModel}

// toolNode is a value on the way of ToolPlaces: the paths that begin alike share it.
type toolNode struct {
	name  string
	place string      // of a tool: its path in ToolPlaces
	elem  *toolNode   // of an array: its elements
	below []*toolNode // of an object: its members on the way
}

var toolNodes = func() *toolNode {
	root := &toolNode{}
	for _, place := range ToolPlaces {
		n := root
		for name := range strings.SplitSeq(place, ".") {
			name, list := strings.CutSuffix(name, "[]")
			next := n.member(name)
			if next == nil {
				next = &toolNode{name: name}
				n.below = append(n.below, next)
			}
			if n = next; list {
				if n.elem == nil {
					n.elem = &toolNode{}
				}
				n = n.elem
			}
		}
		n.place = place
	}
	return root
}()

// member returns the node of a member, case ignored, or nil when no place is there.
func (n *toolNode) member(name string) *toolNode {
	for _, m := range n.below {
		if family.SameName(name, m.name) {
			return m
		}
	}
	return nil
}

// model reads one value and returns how a tool there names a model, or "". A value that has not the shape of a place
// holds no tool. After a find the rest is not read.
func (n *toolNode) model(c *family.Cursor) string {
	if n == nil {
		c.Skip()
		return ""
	}
	if n.place != "" {
		if name := toolModel(c); name != "" {
			return n.place + "." + name
		}
		return ""
	}
	switch c.Next() {
	case '[':
		c.Step()
		for c.Next() != ']' {
			if name := n.elem.model(c); name != "" {
				return name
			}
		}
		c.Step()
	case '{':
		c.Step()
		for c.Next() != '}' {
			if name := n.member(c.Text()).model(c); name != "" {
				return name
			}
		}
		c.Step()
	default:
		c.Skip()
	}
	return ""
}

// otherModel refuses a body that names another model than "model": a member of OtherModelMembers, or a tool at one of
// ToolPlaces that is not the caller's own and has a model. Every occurrence of a member is looked at and null means
// "not set".
func otherModel(operation string, body []byte, members []family.Member) error {
	if name := family.RouterModelMember(body, members); name != "" {
		return family.OtherModel(name)
	}
	for _, n := range toolNodes.below {
		if n.name == "input" && operation != OperationResponses {
			continue
		}
		for _, m := range family.MembersNamed(members, n.name) {
			if name := n.model(family.NewCursor(body[m.Start:m.End])); name != "" {
				return family.OtherModel(name)
			}
		}
	}
	return nil
}

// toolsModel reads the list of the tools of a tool and returns how one of them names a model, or "".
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
// content, and so is a definition without a type. The model of an image tool makes the images and answers nothing;
// the one of its "svg" is a language model that writes the file, and it is refused.
// The type may come after what it decides about, and a second type hides none.
func toolModel(c *family.Cursor) string {
	if c.Next() != '{' {
		c.Skip()
		return ""
	}
	c.Step()
	var ran, notImages bool // a type of a tool that is not the caller's; one that is not an image tool's
	var own, svg, inside string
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
			keep(&own, toolModelMember)
			c.Skip()
		case family.SameName(name, "svg") && c.Next() == '{':
			c.Step()
			for c.Next() != '}' {
				if family.SameName(c.Text(), "model") && c.Next() != 'n' {
					keep(&svg, toolSVGModel)
				}
				c.Skip()
			}
			c.Step()
		case family.SameName(name, "tools"):
			keep(&inside, toolsModel(c))
		case family.SameName(name, "parameters") && c.Next() == '{':
			c.Step()
			for c.Next() != '}' {
				switch name := c.Text(); {
				case family.SameName(name, "model") && c.Next() != 'n':
					keep(&own, toolSettingModel)
					c.Skip()
				case family.SameName(name, "analysis_models") && c.Next() != 'n':
					keep(&own, toolSettingsModels)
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
	case svg != "":
		return svg
	}
	return inside
}
