package document

const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// PageBudget reports whether a page may hold the given total of document body
// bytes. An adapter can provide a budget for its response format.
type PageBudget func(totalBodyBytes int) bool

type Page struct {
	Documents []Document
	NextToken string

	limit     uint32
	budget    PageBudget
	bodyBytes int
}

func newPage(size uint32, budget PageBudget) (Page, error) {
	if size > MaxPageSize {
		return Page{}, ErrResourceLimit
	}
	if size == 0 {
		size = DefaultPageSize
	}
	return Page{limit: size, budget: budget}, nil
}

// Full reports whether the page has reached its document count limit.
func (p *Page) Full() bool {
	return len(p.Documents) >= int(p.limit)
}

// Add appends the document if both budgets allow it. If even the first result
// does not fit, it returns an error because a continuation could not advance.
func (p *Page) Add(doc Document) (bool, error) {
	if p.Full() {
		return false, nil
	}
	bodyBytes := p.bodyBytes + len(doc.Body)
	if p.budget != nil && !p.budget(bodyBytes) {
		if len(p.Documents) == 0 {
			return false, ErrResourceLimit
		}
		return false, nil
	}

	p.Documents = append(p.Documents, doc)
	p.bodyBytes = bodyBytes
	return true, nil
}
