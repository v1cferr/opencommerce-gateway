# CommerceBench-BR — evaluation plan

Research question: does a regionalized multi-provider, evidence-grounded pipeline improve useful commercial search precision over generalist systems in Brazil?

Start with 20–30 pilot queries, then target approximately 200 annotated cases: exact products, multiple constraints, price comparison, CEP logistics, compatibility, services, ambiguity and adversarial input. Use synthetic/public test CEPs, not personal addresses. Compare deterministic gateway, Anthropic-assisted gateway, regional tools and ChatGPT shopping modes where accessible. Run equivalent queries in close temporal windows; record model/version/config, provider versions, timestamps, failures, costs and repeated runs. Separate offline replay from live web evaluations; blind human adjudication where practical.

Metrics: Precision@K, recall where ground truth supports it, nDCG, entity matching F1, verified attribute/price/stock/shipping accuracy, freshness, abstention, verification coverage, cost and latency percentiles. Proposed RVP@K = count of top-K results satisfying relevance, verified regional delivery, verified offer and hard constraints / K; missing slots count as failures. Report confidence intervals, limitations and coverage, not only precision. Proposed metric is not established or validated. No results yet.

References to verify before use:

- <https://github.com/wbsg-uni-mannheim/WebMall>
- <https://github.com/wbsg-uni-mannheim/WebMall-Interfaces>
- <https://github.com/amazon-science/esci-data>
- <https://github.com/princeton-nlp/webshop>

Publish sanitized fixtures and evaluation code only where licensing and terms permit.
