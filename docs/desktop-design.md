# Drydock desktop design rule

Treat every screen as part of one product. Reuse the existing flat navy workbench, layout spacing, type scale, tokens, accessible focus states, and primary/secondary action treatments. Put the primary action in the same place on comparable cards; keep quieter actions together and provide a visible label or chevron for disclosures. Keep Chat central. Do not add a new visual style for a new provider or integration.

Provider-neutral controls use labels such as Model connection and Check with LLM. Put provider-specific names in the provider chooser, setup instructions, or status details. Testing a provider is not the same as using it for Chat. Device, account, and credential information must never be inferred from a generic success badge.

Use compact sentence-case labels and reserve filled buttons for the one primary action in a panel. Place that action at the end of the related content, aligned to the trailing edge. Make disclosure rows visibly interactive with a full-row hit target, a clear chevron, and keyboard focus; keep secondary detail collapsed without hiding the main action. References: [Microsoft Fluent accordion](https://fluent2.microsoft.design/components/web/react/core/accordion/usage), [Google Material buttons](https://m3.material.io/components/buttons/overview), and [AWS Cloudscape buttons](https://cloudscape.design/components/button/?tabId=usage).

The footer identifies the running build, not the binary waiting to be refreshed. To build a local desktop engine with the package version in its footer, use `make desktop-local`.

## Workbench control hierarchy

Use one blue primary action per task, quiet secondary controls, and visibly distinct status labels. Keep native disclosure semantics and a consistent chevron on expandable rows. Use spacing instead of stacked divider rules. Keep required inputs visible; reserve disclosures for optional settings and supporting detail. Preserve keyboard focus cues and the file tree’s folder controls.

## Drydock mark and palette

The canonical mark is the three-stroke SVG in the web assets. Use slate #17212B for the console frame, blue #2563C9 for primary actions, yellow-gold #E0A100 for attention, and orange-red #D1433B for errors and destructive actions. Use contrast-adjusted tints where needed. Verified status retains its distinct green signal; it is not a brand color. Keep the existing tool, file, and navigation icon colors. Regenerate the native PNG, ICNS and ICO with the desktop icon script when the SVG changes.
