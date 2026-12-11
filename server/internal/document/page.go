package document

const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// PageBudget prepares the document to retain and accounts for its response
// bytes. Prepare may project fields and must preserve the document metadata.
type PageBudget struct {
	Limit   int
	Prepare func(*Document) (projected *Document, size int, err error)
}

type Page struct {
	Documents []*Document
	NextToken string

	limit        uint32
	budget       *PageBudget
	encodedBytes int
}

func newPage(size uint32, budget *PageBudget) (Page, error) {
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

// Size returns the requested maximum number of documents.
func (p *Page) Size() uint32 { return p.limit }

// Add appends the document if both budgets allow it. If even the first result
// does not fit, it returns an error because a continuation could not advance.
func (p *Page) Add(doc *Document) (bool, error) {
	if p.Full() {
		return false, nil
	}
	if p.budget != nil {
		projected, size, err := p.budget.Prepare(doc)
		if err != nil {
			return false, err
		}
		if size > p.budget.Limit-p.encodedBytes {
			if len(p.Documents) == 0 {
				return false, ErrResourceLimit
			}
			return false, nil
		}
		p.encodedBytes += size
		doc = projected
	}
	p.Documents = append(p.Documents, doc)
	return true, nil
}
