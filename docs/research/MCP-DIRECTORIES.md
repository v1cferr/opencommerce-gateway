# Listing the server in public directories

Read on 2027-01-01. Nothing was registered or submitted: that, a release and any change of the license are decisions of the maintainer.

## Official MCP Registry

| Question                   | What its pages say                                                                                                                                                                                                                                                                                    |
| -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| State                      | [In preview](https://modelcontextprotocol.io/registry/about): it may change, and its data may be reset                                                                                                                                                                                                |
| License                    | It takes [open-source and closed-source servers](https://modelcontextprotocol.io/registry/about), so the source-available license of this project is no obstacle. What is listed about a server becomes [public domain](https://modelcontextprotocol.io/registry/terms-of-service), the code does not |
| A server that runs locally | Yes, when [its package is public](https://modelcontextprotocol.io/registry/package-types), such as an OCI image on `ghcr.io` or a file of a GitHub release                                                                                                                                            |
| A server by its address    | Only when everyone can reach it. Private ones are not accepted                                                                                                                                                                                                                                        |
| Proof of the name          | `io.github.<user>` with a GitHub sign-in, and a label in the image that repeats the name                                                                                                                                                                                                              |
| Not said                   | Whether a version can be changed or deleted later                                                                                                                                                                                                                                                     |

It is possible once there is a public image. That waits for the first release (#54) and for the check of the name in [ADR 0005](../adr/0005-license.md). The remote profile of one person is private, and is not for it.

## ChatGPT directory

[OpenAI asks](https://developers.openai.com/apps-sdk/deploy/submission) for a verified person or company, a stable public address, a proof of the domain, pages with privacy, terms and support, and test cases. It takes no fixed tokens, and [its tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels) is not for public listings. So it takes a service that somebody runs for the public, with accounts for people and the right to show what stores publish. This project is for running at home, and has none of that.

**Recommendation:** the registry after the first release, with an OCI image. The directory of ChatGPT not for now.
