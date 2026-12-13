package mcpcard

import "slices"

// ViewShape describes edits to a generated view. Label rules match original
// labels and apply inside sections as well. Sections selects siblings by title.
type ViewShape struct {
	Title    *string           `json:"title,omitempty"`
	Hide     []string          `json:"hide,omitempty"`
	Order    []string          `json:"order,omitempty"`
	Rename   map[string]string `json:"rename,omitempty"`
	Limit    *uint             `json:"limit,omitempty"`
	Sections *[]string         `json:"sections,omitempty"`
}

// Apply returns a shaped view without modifying the source document.
func (shape ViewShape) Apply(view View) View {
	if shape.Title != nil {
		view.Title = *shape.Title
	}
	view.Blocks = shape.applyBlocks(view.Blocks)
	return view
}

func (shape ViewShape) applyBlocks(blocks []Block) []Block {
	result := slices.Clone(blocks)
	if shape.Sections != nil {
		var sections []Block
		for _, block := range blocks {
			if block.Type == BlockSection && slices.Contains(*shape.Sections, block.Title) {
				sections = append(sections, block)
			}
		}
		slices.SortStableFunc(sections, func(a, b Block) int {
			return slices.Index(*shape.Sections, a.Title) - slices.Index(*shape.Sections, b.Title)
		})
		result = result[:0]
		for _, block := range blocks {
			if block.Type != BlockSection {
				result = append(result, block)
			} else if len(sections) > 0 {
				result = append(result, sections[0])
				sections = sections[1:]
			}
		}
	}
	for i, block := range result {
		switch block.Type {
		case BlockSection:
			block.Blocks = shape.applyBlocks(block.Blocks)
		case BlockFields:
			if len(shape.Hide)+len(shape.Order)+len(shape.Rename) > 0 {
				labels := make([]string, len(block.Fields))
				for i, field := range block.Fields {
					labels[i] = field.Label
				}
				var fields []Field
				for _, j := range shape.labelIndexes(labels) {
					field := block.Fields[j]
					field.Label = shape.label(field.Label)
					fields = append(fields, field)
				}
				block.Fields = fields
			}
		case BlockTable:
			if shape.Limit != nil && *shape.Limit < uint(len(block.Rows)) {
				block.Rows = block.Rows[:*shape.Limit]
			}
			if len(shape.Hide)+len(shape.Order)+len(shape.Rename) > 0 {
				indexes := shape.labelIndexes(block.Columns)
				columns := make([]string, len(indexes))
				for i, j := range indexes {
					columns[i] = shape.label(block.Columns[j])
				}
				rows := make([][]string, len(block.Rows))
				for i, row := range block.Rows {
					rows[i] = make([]string, len(indexes))
					for k, j := range indexes {
						if j < len(row) {
							rows[i][k] = row[j]
						}
					}
				}
				block.Columns, block.Rows = columns, rows
			}
		}
		result[i] = block
	}
	return result
}

func (shape ViewShape) labelIndexes(labels []string) []int {
	indexes := make([]int, 0, len(labels))
	for i, label := range labels {
		if !slices.Contains(shape.Hide, label) {
			indexes = append(indexes, i)
		}
	}
	rank := func(label string) int {
		if i := slices.Index(shape.Order, label); i >= 0 {
			return i
		}
		return len(shape.Order)
	}
	slices.SortStableFunc(indexes, func(a, b int) int {
		return rank(labels[a]) - rank(labels[b])
	})
	return indexes
}

func (shape ViewShape) label(label string) string {
	if renamed, ok := shape.Rename[label]; ok {
		return renamed
	}
	return label
}
