# Installer background and text design

## Intent and scope
Improve readability of the standalone OAuth Manager installer, especially the page background and text outside the white setup sections.

## Design
Use a pale blue-gray page canvas with a restrained top gradient, dark navy main text, high-contrast slate body text, and indigo accent text. Extend the same canvas and readable colors to loading and error states. Force the embedded Commander connection block into its supported light theme so browser dark-mode preference cannot create a dark panel with mismatched light-section styling.

## Approaches
A full dark theme would require changing the light setup sections and integrated component styles. A neutral page with only text tweaks would not resolve the globally dark SDK shell. The selected approach uses a light, layered installer background and aligns the SDK connection block with the existing white sections.

## Constraints and success
Scope stays in the installer. Keep existing install behavior and white configuration sections. Verify production build, typecheck, and formatting. The installer stays readable under light and dark system preferences.

## Implementation calls
Use installer-specific CSS variables and `color-scheme: light` at the document root. Use the Commander connection component's supported `data-dcmsdk-theme="light"` override.
