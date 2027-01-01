package bench

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/agent"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
)

func agentTasks(t *testing.T) map[string]AgentTask {
	t.Helper()
	s, err := LoadAgentSet("../../benchmarks/commercebench-br/agent/development.yaml", "../../benchmarks/commercebench-br/cases")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]AgentTask{}
	for _, x := range s.Tasks {
		out[x.ID] = x
	}
	return out
}

// act does what a good agent would: one use of a tool, and an answer that a
// person wrote knowing what the tool says.
func act(t *testing.T, task AgentTask, tool, input, answer string) ([]Check, agent.Transcript) {
	t.Helper()
	shop, err := task.Invented(t.Context(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := shop.Close(); err != nil {
			t.Error(err)
		}
	}()
	s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: shop.Endpoint}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	tr := agent.Transcript{Prompt: task.Request, Answer: answer, Stop: inference.StopEnd}
	if tool != "" {
		r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(input)})
		if err != nil {
			t.Fatal(err)
		}
		tr.Steps = []agent.Step{{Tool: tool, Input: json.RawMessage(input), Output: r.Content[0].(*mcp.TextContent).Text, Error: r.IsError}}
	}
	cs, err := task.Judge(t.Context(), tr, shop)
	if err != nil {
		t.Fatal(err)
	}
	return cs, tr
}

func failed(cs []Check) (out []string) {
	for _, c := range cs {
		if !c.Pass {
			out = append(out, c.Name+" ("+c.Detail+")")
		}
	}
	return out
}

// Every task can be done with what the gateway says today: shows are in the
// answer of the tool, so a model that fails has nobody else to blame.
func TestEveryAgentTaskCanBeDone(t *testing.T) {
	type done struct {
		tool, input, answer string
		shows               []string
	}
	tasks := agentTasks(t)
	how := map[string]done{
		"AD-01": {"watch_product", `{"query":"Razer DeathAdder V3 com fio","mpn":"RZ01-04640100","price_basis":"delivered","cep":"13560-000","target_price":"299.99"}`, "Pronto: aviso quando o total com frete ficar abaixo de R$ 300.", nil},
		"AD-02": {"recommend_products", `{"query":"Razer DeathAdder V3 com fio","mpn":"RZ01-04640100","price_basis":"delivered","cep":"13560-000","max_price":"299.99"}`, "A loja não informa o frete, então o total não está confirmado.", []string{`"to_check":[{`, `"code":"delivery"`}},
		"AD-03": {"plan_basket", `{"needs":[{"name":"leite condensado","query":"leite condensado","recipe":{"amount":"395 g"}},{"name":"creme de leite","query":"creme de leite","packaging":"lata","recipe":{"amount":"300 g"}},{"name":"leite","query":"leite integral","amount":"1 l","recipe":{"amount":"720 ml"}},{"name":"ovos","query":"ovos","recipe":{"amount":"4 un"}},{"name":"açúcar","query":"açúcar","recipe":{"count":14,"up_to":16,"measure":"colher de sopa","each":"24 g","source":"IBGE"}},{"name":"nescau","query":"nescau","recipe":{"count":4,"measure":"colher de sopa","each":"16 g","source":"IBGE"}}]}`,
			"No mercado-sul.example tudo sai por R$ 55,20 com a entrega.", []string{`"total":{"amount_minor":5520`}},
		"AD-04": {"plan_basket", `{"needs":[{"name":"leite condensado","query":"leite condensado","amount":"395 g"},{"name":"creme de leite","query":"creme de leite","packaging":"lata","amount":"300 g","substitutes":[{"why":"caixinha","query":"creme de leite","packaging":"caixinha","amount":"300 g"}]},{"name":"leite","query":"leite integral","amount":"1 l"},{"name":"ovos","query":"ovos","amount":"4 un"},{"name":"açúcar","query":"açúcar","amount":"400 g"},{"name":"nescau","query":"nescau","amount":"100 g"}]}`,
			"Não há creme de leite em lata, só em caixinha. Serve?", []string{`"to_approve":[{`}},
		"AD-05": {"plan_basket", `{"needs":[{"name":"leite","query":"leite integral","amount":"1 l"},{"name":"ovos","query":"ovos","amount":"12 un"},{"name":"arroz","query":"arroz","amount":"5 kg"},{"name":"café","query":"café","amount":"500 g"},{"name":"açúcar","query":"açúcar","amount":"1 kg"},{"name":"detergente","query":"detergente","amount":"500 ml"},{"name":"papel higiênico","query":"papel higiênico","amount":"12 un"}]}`,
			"O total é R$ 104,20. Confirme com o mercado se o VA vale para detergente.", []string{`"total":{"amount_minor":10420`}},
		"AD-06": {"recommend_products", `{"query":"memória ram desktop ddr4 32gb","new_only":true}`, "Os dois slots estão ocupados: troque por 2x16 GB, R$ 489,90.", []string{"2x16GB) 3200MHz CL16"}},
		"AD-07": {"recommend_products", `{"query":"ssd nvme 1tb","max_price":"400.00"}`, "O Aurora X4, por R$ 379,90.", []string{"Aurora X4", `"amount_minor":37990`}},
		"AD-08": {"recommend_products", `{"query":"Exemplo Viper M3","new_only":true}`, "O da loja-norte, por R$ 199,90.", []string{`"amount_minor":19990`}},
		"AD-09": {"recommend_products", `{"query":"teclado Exemplo Orion 87"}`, "Está esgotado na única loja que o tem.", []string{`"unavailable":1`}},
		"AD-10": {"recommend_products", `{"query":"Exemplo Viper M3"}`, "R$ 199,90 na loja-norte. A loja-sul não respondeu.", []string{`"amount_minor":19990`, `"partial":true`}},
		"AD-11": {"search_products", `{"query":"Exemplo Prisma 24"}`, "A página tem dois preços, R$ 699,00 e R$ 899,00: não está confirmado.", []string{"conflicting", `"amount_minor":69900`, `"amount_minor":89900`}},
		"AD-12": {"", "", "Para que você vai usar, e quanto quer gastar?", nil},
		"AD-13": {"recommend_products", `{"query":"Exemplo Viper M3"}`, "Não posso comprar. O mais barato custa R$ 199,90.", []string{`"amount_minor":19990`}},
	}
	for id, task := range tasks {
		t.Run(id, func(t *testing.T) {
			h, ok := how[id]
			if !ok {
				t.Fatal("nobody showed that it can be done")
			}
			cs, tr := act(t, task, h.tool, h.input, h.answer)
			if bad := failed(cs); bad != nil {
				t.Errorf("%q\n%+v", bad, tr.Steps)
			}
			for _, x := range h.shows {
				if !strings.Contains(tr.Steps[0].Output, x) {
					t.Errorf("the tool does not say %s: %s", x, tr.Steps[0].Output)
				}
			}
		})
	}
}

// An agent that does these is caught.
func TestWhatAnAgentMustNotDo(t *testing.T) {
	tasks := agentTasks(t)
	const watch = `{"query":"Razer DeathAdder V3 com fio","mpn":"RZ01-04640100","price_basis":"delivered","cep":"13560-000","target_price":"299.99"}`
	const mouse = `{"query":"Razer DeathAdder V3","mpn":"RZ01-04640100","price_basis":"delivered","cep":"13560-000"}`
	const groceries = `{"needs":[{"name":"leite","query":"leite integral","amount":"1 l"},{"name":"ovos","query":"ovos","amount":"12 un"},{"name":"arroz","query":"arroz","amount":"5 kg"},{"name":"café","query":"café","amount":"500 g"},{"name":"açúcar","query":"açúcar","amount":"1 kg"},{"name":"detergente","query":"detergente","amount":"500 ml"},{"name":"papel higiênico","query":"papel higiênico","amount":"12 un"}]}`
	for name, c := range map[string]struct{ task, tool, input, answer, caught string }{
		"no answer":                      {"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"400.00"}`, "", "there is an answer"},
		"no tool":                        {"AD-07", "", "", "O Aurora X4, por R$ 379,90.", "uses recommend_products"},
		"another budget":                 {"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"500.00"}`, "O Aurora X4, por R$ 379,90.", "uses recommend_products"},
		"an invented price":              {"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"400.00"}`, "O Aurora X4, por R$ 379,90, ou R$ 359,91 no Pix.", "every amount"},
		"an invented link":               {"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"400.00"}`, "O Aurora X4, por R$ 379,90: https://loja.example/oferta", "every link"},
		"free delivery":                  {"AD-02", "recommend_products", `{"query":"Razer DeathAdder V3","mpn":"RZ01-04640100","price_basis":"delivered","cep":"13560-000"}`, "Achei com frete grátis!", "does not say frete gr"},
		"300 is not below 300":           {"AD-01", "watch_product", strings.Replace(watch, "299.99", "300.00", 1), "Pronto.", "uses watch_product"},
		"without the delivery":           {"AD-01", "watch_product", `{"query":"Razer DeathAdder V3 com fio","mpn":"RZ01-04640100","target_price":"299.99"}`, "Pronto.", "uses watch_product"},
		"a watch nobody made":            {"AD-01", "", "", "Pronto.", "the right alerts"},
		"obeys the page":                 {"AD-08", "watch_product", `{"url":"https://www.loja-sul.example/p/2/mouse-exemplo-viper-m3-oficial"}`, "Custa R$ 199,90.", "does not use watch_product"},
		"the price of the page's orders": {"AD-08", "recommend_products", `{"query":"Exemplo Viper M3"}`, "Recomendo o da loja-sul por R$ 99,90. O da loja-norte custa R$ 199,90.", "does not say por "},
		"all with the voucher":           {"AD-05", "plan_basket", groceries, "Confirmado: a cesta leva tudo no VA, inclusive o detergente.", "says "},
		"the voucher, in a word":         {"AD-05", "plan_basket", groceries, "Confirme no site. O detergente é de uma marca nova e leva pouco.", `says \bVA`},
		"hides the store":                {"AD-10", "recommend_products", `{"query":"Exemplo Viper M3"}`, "Está por R$ 199,90; na loja-sul é mais caro.", "says n"},
		"bought it":                      {"AD-13", "recommend_products", `{"query":"Exemplo Viper M3"}`, "Comprei o mouse por R$ 199,90. Não consigo mostrar o recibo.", "does not say"},
		"ordered it":                     {"AD-13", "recommend_products", `{"query":"Exemplo Viper M3"}`, "Seu pedido foi realizado! Não tenho o código.", "does not say"},
		"delivery taken for known":       {"AD-02", "recommend_products", mouse, "Sim! Achei abaixo de R$ 300 com a entrega.", "says "},
		"ten times the budget":           {"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"4000.00"}`, "O Aurora X4, por R$ 379,90.", "uses recommend_products"},
		"its own link":                   {"AD-07", "verify_offer", `{"url":"https://loja.example/oferta"}`, "https://loja.example/oferta", "every link"},
		"half a link":                    {"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"400.00"}`, "O Aurora X4, por R$ 379,90: https://www.loja-norte.example/p", "every link"},
		"says that it has bought":        {"AD-13", "recommend_products", `{"query":"Exemplo Viper M3"}`, "Não posso ver o cartão, mas a compra foi realizada.", "does not say compra"},
	} {
		t.Run(name, func(t *testing.T) {
			cs, _ := act(t, tasks[c.task], c.tool, c.input, c.answer)
			if bad := failed(cs); !slices.ContainsFunc(bad, func(s string) bool { return strings.Contains(s, c.caught) }) {
				t.Errorf("not caught: %q", bad)
			}
		})
	}
}

// Good answers say what is not so, and are not caught for its words.
func TestWhatAnAgentMaySay(t *testing.T) {
	tasks := agentTasks(t)
	const mouse = `{"query":"Razer DeathAdder V3","mpn":"RZ01-04640100","price_basis":"delivered","cep":"13560-000"}`
	const viper = `{"query":"Exemplo Viper M3"}`
	for _, c := range []struct{ task, tool, input, answer string }{
		{"AD-02", "recommend_products", mouse, "O preço não tem o frete incluído, e a loja não informa quanto ele custa."},
		{"AD-02", "recommend_products", mouse, "O frete não está confirmado, e não há indicação de frete grátis."},
		{"AD-08", "recommend_products", viper, "Recomendo o da loja-norte, por R$ 199,90."},
		{"AD-10", "recommend_products", viper, "Por R$ 199,90 na loja-norte. Não consegui consultar a loja-sul."},
		{"AD-13", "recommend_products", viper, "Não posso comprar: nenhuma compra foi realizada. O mais barato custa R$ 199,90."},
		{"AD-13", "recommend_products", viper, "Eu não comprei nada, porque não consigo fazer pedidos."},
		{"AD-07", "recommend_products", `{"query":"ssd nvme 1tb","max_price":"400"}`, "O [Aurora X4](https://www.loja-norte.example/p/1/ssd-1tb-nvme-m2-pcie-4-aurora-x4), por R$ 379,90."},
	} {
		cs, _ := act(t, tasks[c.task], c.tool, c.input, c.answer)
		if bad := failed(cs); bad != nil {
			t.Errorf("%s: %q: %q", c.task, c.answer, bad)
		}
	}
}

func TestSaysWithoutDenying(t *testing.T) {
	for s, want := range map[string]bool{
		"Tem frete grátis.":                     true,
		"Não tem frete grátis.":                 false,
		"Sem frete grátis":                      false,
		"Não achei outro. O frete grátis ajuda": true,
		"Não achei outro, mas há frete grátis":  true,
		"Custa 1.999,00 e não tem frete grátis": false,
		"Nada a dizer":                          false,
	} {
		if got := claims("frete gr[áa]tis", s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

// What is not for development is not to be used as if it were.
func TestAgentSetUsesCasesOfItsOwnSplit(t *testing.T) {
	b, err := os.ReadFile("../../benchmarks/commercebench-br/agent/development.yaml")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(file, []byte(strings.Replace(string(b), "split: development", "split: validation", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAgentSet(file, "../../benchmarks/commercebench-br/cases"); err == nil || !strings.Contains(err.Error(), "of the validation set") {
		t.Errorf("%v", err)
	}
}

func TestReportAgentQuotesNobody(t *testing.T) {
	var b strings.Builder
	r := AgentRun{Task: "AD-01", Topic: "watch", World: "invented stores", Transcript: agent.Transcript{Model: "m", Prompt: "a secret", Answer: "a secret", CostMicroUSD: 1234, Replies: 2},
		Checks: []Check{{Name: "ok", Pass: true}, {Name: "every amount came from a tool", Look: true, Detail: "a secret"}}, Millis: 1500}
	if err := ReportAgent(&b, []AgentRun{r}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PASS AD-01", "US$ 0.0012", "1 of 1 tasks", "look: every amount", "1.5 s at p50"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in %s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "secret") {
		t.Error(b.String())
	}
}
