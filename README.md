# Proposal & SOW Builder with E-Sign Acceptance

Part of **Open MSME**, open-source tools for micro and small businesses in India and the Philippines
(hub: https://sreenivas-sadhu-prabhakara.github.io/openmsme/).

## What it does

Consultants send proposals as emailed PDFs with no structured acceptance, then argue about scope later. This tool:

- builds a proposal or statement of work from your own **reusable text blocks** (scope, deliverables, timeline,
  assumptions, exclusions, terms) and your own **rate card**;
- prices it exactly in **paise or centavos** (quantity × rate, rounded half up per line, total = sum of rounded lines);
- **issues** it as a frozen, numbered version with a SHA-256 **content fingerprint** and an unguessable link;
- **prepares** the email or WhatsApp message for you to send yourself (it sends nothing), and keeps "prepared" apart
  from "marked sent by you";
- records when the client page is **opened in a browser** (by a script on the page, so a link preview that only
  downloads it is not counted);
- captures the client's **typed-name acceptance** of exactly that version, timestamped, tied to its fingerprint, and
  gives the client a printable **receipt** whose code is the hash of their acceptance entry;
- keeps every one of those events in an **append-only log, hash-chained with SHA-256**, with a check that re-walks it
  and names the entry where it breaks.

Rules that keep it honest:

- A version cannot change once issued. Editing the draft, a block or a rate later changes nothing the client was shown.
  The workspace tells you when the draft differs from the issued version.
- Only the latest live version accepts. A superseded, withdrawn or expired version refuses, and so does a second
  acceptance. An accepted proposal is closed; **Duplicate** starts a change proposal.
- The validity date ends at midnight on the market's clock (IST for India, PHT for the Philippines), not UTC.
- If a new version is issued while the client has the old page open, their acceptance is refused because the
  fingerprint they saw is no longer the live one.
- If the person accepting types an email different from the one the version was addressed to, the workspace says so.
  Anyone holding the link can accept.

## Who it's for

Freelancers, agencies and IT and consulting MSMEs in India and the Philippines who quote for scoped work.

Related Open MSME tools: track hours against what was accepted with the
[Retainer Burn & Scope-Creep Meter](https://sreenivas-sadhu-prabhakara.github.io/retainer-burn-scope-creep-meter/), and bill
international clients with the
[Multi-Currency Timesheet & Billing for VA Teams](https://sreenivas-sadhu-prabhakara.github.io/multi-currency-timesheet-billing-va/).

## The rules it implements

The tool does not decide whether an acceptance is legally binding. These are the provisions its design takes account of.

| Rule | What the tool does with it | Source (read 29 December 2026) |
|---|---|---|
| India, Information Technology Act 2000, **s.10A**: a contract is not unenforceable solely because offer and acceptance were expressed electronically | Records an electronic acceptance of a fixed version. It does not make anything enforceable. | [IT Act 2000 as amended, PRS India copy](https://prsindia.org/files/bills_acts/bills_parliament/2021/IT%20Act,%202000.pdf) |
| India, IT Act 2000 **s.3A and the Second Schedule**: an "electronic signature" is a technique specified in the Second Schedule | A typed name and a tick box is **not** a Second Schedule technique. The tool calls it a typed-name acceptance, never a digital or s.3A signature. | same |
| India, IT Act 2000 **s.1(4) and the First Schedule**: the Act does not apply to negotiable instruments other than cheques, powers of attorney, trusts, wills, or contracts for the sale or conveyance of immovable property | Do not use this tool for those. | same |
| Philippines, Electronic Commerce Act, **RA 8792 s.5(d)** (definition) and **s.8** (an electronic signature is equivalent to a written one if a prescribed procedure, not alterable by the parties, identifies the party, is reliable and appropriate, is needed to proceed, and lets the other party verify it) | Gives the signer a receipt code they can check against the record, and fixes each version so it cannot be altered after issue. **Whether that meets s.8 is for a court, not this tool.** The owner of the data file can still rewrite it. | [RA 8792, WIPO Lex text](https://www.wipo.int/wipolex/es/text/225418) (approved 14 June 2000) |

Taxes: the tool computes no GST or VAT. Each proposal must say plainly whether its amounts exclude tax, include it,
or carry none, and that sentence is printed under the price and repeated in the acceptance statement.

## Install and run

Needs Go 1.25 or later. Standard library only.

```sh
go build .
./proposal-sow-builder-e-sign-acceptance -addr 127.0.0.1:8080 -share-addr 127.0.0.1:8081 -data ./proposal-sow-builder-e-sign-acceptance-data.json
```

- `-addr` is **your workspace**. Keep it on loopback. It answers only to its own loopback Host name and refuses
  writes that are not `application/json`, so another web page in your browser cannot drive it.
- `-share-addr` is the **client-link server**. It serves the client pages (`/p/<link>`) and their assets and
  nothing else: no workspace, no API, no other proposal. Leave it empty and it is off, and the workspace says that
  no link will open.
- Your client's browser has to reach the client-link server. The tool cannot arrange that. Put a tunnel or reverse
  proxy that you trust in front of `-share-addr`, then set its public address (for example
  `https://proposals.example.com`) under **Record and settings**. The workspace warns if that address is a
  loopback or local-network one.

Tests: `gofmt -l .`, `go vet ./...`, `go test ./...`.

## Scope and accuracy: what it does NOT do

- **Not a digital signature or certificate.** No Aadhaar eSign, no DSC, no identity check. The name is typed, and
  the link is the only credential: anyone it is forwarded to can accept.
- **Times are this computer's clock**, in UTC with the market's local time beside it. There is no trusted
  third-party timestamp. If the clock is wrong, the record is wrong.
- **"Opened" is not "read", and not proof of who opened it.** Some mail scanners run scripts and would count as an
  open. The connection address recorded is what this server saw; behind a tunnel it is the tunnel's own address.
- **The hash chain finds an entry that was changed, inserted, or removed from the middle.** Entries cut off the end
  of the file (the newest acceptance or withdrawal, say) leave no break, and it cannot detect someone who rewrites the
  whole file and recomputes every hash. The client's receipt code is what exposes both.
- It sends no email or WhatsApp. It prepares a `mailto:` or `wa.me` link that you tap on your own device. "Marked
  sent" is your own statement.
- No tax calculation, no currency conversion, no invoicing, no payment milestones, no counter-signature by the
  provider, no decline button.
- One currency per proposal, INR or PHP. A proposal's priced lines cannot be relabelled into another currency.
- Each line is limited to 1,000,000 units, and amounts to 1,000 crore rupees or ten billion pesos.

## Your data

Everything is in one JSON file (the `-data` path, mode 600), written atomically. It holds your clients' names,
emails, phone numbers, typed signatures, browser strings and connection addresses. It can be read by your user
account on this computer, by an administrator of this computer, and by anyone you copy the file or a backup to.
An empty, cut-off or unreadable file is refused at start-up rather than opened as an empty record. The evidence
export is named by proposal number only, and link tokens are removed from it.
The tool makes no outbound network connection.

MIT licence.
