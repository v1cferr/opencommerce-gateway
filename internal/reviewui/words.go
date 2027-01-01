package reviewui

import (
	"net/http"
	"strconv"
	"strings"
)

// words are what the pages say, in one language.
type words struct {
	Lang string

	ListTitle, ListIntro, Start, Continue, SeeEnd string
	AnsweredOf, Finished                          string // printf: done, of

	RequestOf, Rules                    string // RequestOf is printf: number, count
	NothingFound, Offers, NoTitle       string
	Need, SoldBy, OpenStore, NewTab     string
	BadAddress                          string
	Matches, MatchesNeed, WouldBuy      string
	Yes, No, Unsure, NoAnswer, Optional string
	Note                                string
	AboutRequest                        string
	Clear, ClearHelp, ClearYes, ClearNo string
	MissingBetter                       string
	SaveNext, SaveEnd, SavePrev         string
	SaveList                            string
	Saving, Saved, SaveFailed           string
	KeysTitle, KeysText, KeysOn         string
	DoneTitle, AllSaved, Missing        string
	Later, ThankYou, NextSteps          string
	CloseStep, RunStep, ToList, KeptIn  string

	Problem, OldPage, BadForm, NotFound, NotSaved string
}

var portuguese = words{
	Lang: "pt-BR",

	ListTitle:  "Avaliação de ofertas",
	ListIntro:  "Cada página tem um pedido e as ofertas que apareceram para ele. Diga se cada oferta atende ao pedido. Não precisa fazer tudo de uma vez: cada resposta fica salva, e dá para mudar depois.",
	Start:      "Começar",
	Continue:   "Continuar de onde parei",
	SeeEnd:     "Ver o que fazer agora",
	AnsweredOf: "Respostas: %d de %d",
	Finished:   "Pronto",

	RequestOf:     "Pedido %d de %d",
	Rules:         "A oferta precisa ter",
	NothingFound:  "Nenhuma oferta apareceu para este pedido. Responda só as perguntas sobre o pedido.",
	Offers:        "Ofertas",
	NoTitle:       "Oferta sem título",
	Need:          "Para este item da lista:",
	SoldBy:        "Vendido por",
	OpenStore:     "Abrir na loja",
	NewTab:        "abre em outra aba",
	BadAddress:    "O endereço desta oferta não pode ser aberto.",
	Matches:       "Esta oferta atende ao pedido?",
	MatchesNeed:   "Esta oferta serve para este item da lista?",
	WouldBuy:      "Você compraria?",
	Yes:           "Sim",
	No:            "Não",
	Unsure:        "Não sei",
	NoAnswer:      "Sem resposta",
	Optional:      "opcional",
	Note:          "Observação",
	AboutRequest:  "Sobre o pedido",
	Clear:         "Dá para atender ao pedido do jeito que está escrito?",
	ClearHelp:     "ou seria preciso perguntar algo antes",
	ClearYes:      "Sim, está claro",
	ClearNo:       "Não, falta perguntar",
	MissingBetter: "Você conhece uma opção melhor que não apareceu?",
	SaveNext:      "Salvar e ir para o próximo",
	SaveEnd:       "Salvar e terminar",
	SavePrev:      "Salvar e voltar ao anterior",
	SaveList:      "Salvar e ver a lista",
	Saving:        "Salvando...",
	Saved:         "Salvo",
	SaveFailed:    "Não deu para salvar. Veja se o programa ainda está aberto no terminal e use um dos botões no fim da página.",
	KeysTitle:     "Atalhos do teclado",
	KeysText:      "J vai para a próxima oferta e K volta. Na pergunta em que você está: 1 é sim, 2 é não, 3 é não sei e 0 apaga a resposta. Tab e as setas também funcionam.",
	KeysOn:        "Usar os atalhos",

	DoneTitle: "Está tudo salvo",
	AllSaved:  "Suas respostas estão guardadas neste computador.",
	Missing:   "Ainda faltam respostas nestes pedidos:",
	Later:     "Pode continuar agora ou outro dia. Para parar, volte ao terminal e aperte Ctrl+C.",
	ThankYou:  "Você respondeu tudo. Obrigado!",
	NextSteps: "O que fazer agora",
	CloseStep: "Volte ao terminal e aperte Ctrl+C para fechar esta página.",
	RunStep:   "Para ver o resultado, rode com a mesma pasta:",
	ToList:    "Voltar para a lista",
	KeptIn:    "Arquivo das respostas:",

	Problem:  "Algo não deu certo",
	OldPage:  "Esta página é de antes, e nada foi salvo por ela. Abra o pedido de novo pela lista e responda por lá.",
	BadForm:  "As respostas não chegaram do jeito esperado, e nada foi salvo. Abra o pedido de novo pela lista.",
	NotFound: "Esta página não existe nesta avaliação.",
	NotSaved: "Não deu para gravar o arquivo das respostas, e nada mudou nele. Volte à página anterior e tente de novo. O terminal mostra o motivo.",
}

var english = words{
	Lang: "en",

	ListTitle:  "Offer review",
	ListIntro:  "Each page has a request and the offers that came up for it. Say if each offer answers the request. There is no need to do it all at once: every answer is saved, and you can change it later.",
	Start:      "Start",
	Continue:   "Continue where I stopped",
	SeeEnd:     "See what to do next",
	AnsweredOf: "Answers: %d of %d",
	Finished:   "Done",

	RequestOf:     "Request %d of %d",
	Rules:         "The offer must have",
	NothingFound:  "No offer came up for this request. Answer only the questions about the request.",
	Offers:        "Offers",
	NoTitle:       "Offer without a title",
	Need:          "For this item of the list:",
	SoldBy:        "Sold by",
	OpenStore:     "Open in the store",
	NewTab:        "opens in another tab",
	BadAddress:    "The address of this offer cannot be opened.",
	Matches:       "Does this offer answer the request?",
	MatchesNeed:   "Does this offer fit this item of the list?",
	WouldBuy:      "Would you buy it?",
	Yes:           "Yes",
	No:            "No",
	Unsure:        "Not sure",
	NoAnswer:      "No answer",
	Optional:      "optional",
	Note:          "Note",
	AboutRequest:  "About the request",
	Clear:         "Can the request be answered as it is written?",
	ClearHelp:     "or would something have to be asked first",
	ClearYes:      "Yes, it is clear",
	ClearNo:       "No, something is missing",
	MissingBetter: "Do you know a better option that did not come up?",
	SaveNext:      "Save and go to the next",
	SaveEnd:       "Save and finish",
	SavePrev:      "Save and go back one",
	SaveList:      "Save and see the list",
	Saving:        "Saving...",
	Saved:         "Saved",
	SaveFailed:    "This could not be saved. Check that the program is still open in the terminal and use one of the buttons at the end of the page.",
	KeysTitle:     "Keyboard shortcuts",
	KeysText:      "J goes to the next offer and K goes back. In the question you are at: 1 is yes, 2 is no, 3 is not sure and 0 takes the answer back. Tab and the arrows work too.",
	KeysOn:        "Use the shortcuts",

	DoneTitle: "Everything is saved",
	AllSaved:  "Your answers are kept on this computer.",
	Missing:   "These requests still need answers:",
	Later:     "You can go on now or another day. To stop, go back to the terminal and press Ctrl+C.",
	ThankYou:  "You answered everything. Thank you!",
	NextSteps: "What to do now",
	CloseStep: "Go back to the terminal and press Ctrl+C to close this page.",
	RunStep:   "To see the result, run this with the same folder:",
	ToList:    "Back to the list",
	KeptIn:    "File of the answers:",

	Problem:  "Something went wrong",
	OldPage:  "This page is from before, and nothing was saved through it. Open the request again from the list and answer there.",
	BadForm:  "The answers did not arrive as expected, and nothing was saved. Open the request again from the list.",
	NotFound: "This page is not in this review.",
	NotSaved: "The file of the answers could not be written, and nothing changed in it. Go back to the page before and try again. The terminal shows why.",
}

// wordsFor picks Portuguese, unless the browser prefers English to it.
func wordsFor(r *http.Request) words {
	best, w := 0.0, portuguese
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			var err error
			if q, err = strconv.ParseFloat(v, 64); err != nil {
				continue
			}
		}
		lang, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if q <= best { // on a tie, the first one
			continue
		}
		switch lang {
		case "pt":
			best, w = q, portuguese
		case "en":
			best, w = q, english
		}
	}
	return w
}
