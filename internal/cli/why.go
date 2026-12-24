package cli

import (
	"fmt"
	"regexp"
	"strings"
)

// A note is only worth reading if it says something that the code doesn't. This
// can't tell a good reason from a bad one, but it can tell when there is none.

var word = regexp.MustCompile(`[A-Za-z][a-z]+|[A-Z]+|[0-9.]+`)

// Words that describe code rather than give a reason.
var plain = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the this that these those and for with from into onto then than its it is are was were be been has have had will would
		can could may each every all any some one two first last new given used using use uses by on in of to a an as at or if we our you they i so not no
		function functions method class line lines code block variable value values list dict array object file script module cell parameter argument result results
		load loads loading read reads reading write writes writing compute computes computing calculate calculates calculating return returns returning
		call calls calling set sets setting get gets getting create creates creating make makes making define defines defining add adds adding
		loop loops looping iterate iterates iterating initialize initializes initialise initialises initializing convert converts converting apply applies applying
		take takes taking print prints printing save saves saving store stores storing run runs running train trains training fit fits fitting evaluate evaluates
		do does doing perform performs performing handle handles handling here there implements implement`) {
		plain[w] = true
	}
}

func words(s string) []string {
	var res []string
	for _, w := range word.FindAllString(s, -1) {
		res = append(res, strings.ToLower(w))
	}
	return res
}

const whyHelp = `Say what the code can't: which idea or fact made you write it this way, what would go wrong or come out differently otherwise.
  Not: "Fills missing ages with the median."
  But: "A few patients over 100 pull the mean up by six years, and age is the strongest feature, so the mean would shift every prediction."`

// checkWhy refuses a reason that is missing, or that only repeats the code.
func checkWhy(flag, why, title string, code []string) error {
	ws := words(why)
	if why == "" {
		return fmt.Errorf("%s is missing.\n%s", flag, whyHelp)
	}
	if strings.EqualFold(strings.Trim(why, ". "), strings.Trim(title, ". ")) {
		return fmt.Errorf("%s only repeats the title.\n%s", flag, whyHelp)
	}
	if len(ws) < 6 {
		return fmt.Errorf("%s is too short to explain anything: %q.\n%s", flag, why, whyHelp)
	}
	known := map[string]bool{}
	for _, l := range code {
		for _, w := range words(l) {
			known[w] = true
			known[strings.TrimSuffix(w, "s")] = true
		}
	}
	fresh := map[string]bool{}
	for _, w := range ws {
		if !plain[w] && !known[w] && !known[strings.TrimSuffix(w, "s")] {
			fresh[w] = true
		}
	}
	if len(fresh) < 3 {
		return fmt.Errorf("%s says what the code does, which the code already says: %q.\n%s", flag, why, whyHelp)
	}
	return nil
}
