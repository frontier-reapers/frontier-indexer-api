# Accessibility

Use [WCAG 2.2 Level AA](https://www.w3.org/TR/WCAG22/) as the target for web documentation and user interfaces. This is a design and testing target, not a conformance claim. There is no user interface or published API yet.

## Review checklist

- **Documentation:** Use meaningful headings and link text, descriptive text alternatives for informative images, and a text equivalent for diagrams. Keep examples copyable as text. Do not rely on colour or images alone to explain a result.
- **Web interfaces:** Prefer native semantic controls with accessible names. Test keyboard-only use, visible and unobscured focus, and logical focus order. Associate instructions and errors with the relevant control, and announce important status changes.
- **Visual presentation:** Check contrast, text resizing, and reflow at narrow widths. Respect reduced-motion preferences where animation is added.
- **API and examples:** Document stable error codes and actionable messages in text. Do not encode meaning only in colour, icons, or formatting in examples or tools.
- **Verification:** Combine automated checks with manual keyboard and screen-reader testing for changed interactions. Record what was checked and any known gaps in the pull request.

Report barriers through the [bug form](https://github.com/frontier-reapers/frontier-indexer-api/issues/new?template=bug-report.yml). Include the affected page or workflow, expected behaviour, and browser or assistive technology if relevant. No medical or other personal information is needed.
