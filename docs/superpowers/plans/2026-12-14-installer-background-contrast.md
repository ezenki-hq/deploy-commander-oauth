# Installer background contrast Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Improve the standalone installer canvas and ensure readable outer text and connection-panel colors under either system color preference.

**Architecture:** Add local CSS for the installer document canvas, typography, loading and error states. Set the connection block's documented theme attribute to light.

**Tech Stack:** React, Tailwind CSS 4, Vite.

**Spec:** `docs/superpowers/specs/2026-12-14-installer-background-design.md`

## Global Constraints

- Modify only installer source files for product code.
- Preserve existing setup flow and configuration section backgrounds.

## Review Focus

- Dark system preference must leave outer text and embedded connection controls readable.
- Loading and error states must use the same readable page canvas.

---

### Task 1: Installer canvas and theme

**Files:**
- Modify: `web/installer/src/style.css`
- Modify: `web/installer/src/App.tsx`

**Interfaces:**
- The app shell uses installer CSS and the Commander connection block accepts the `data-dcmsdk-theme` attribute.

- [ ] Add installer-scoped root and page styles for light color scheme, gradient canvas, navy body text, and contrast-safe slate secondary text.
- [ ] Add loading and error layout classes that share the installer canvas, and replace fixed-color Tailwind text classes that conflict with the new treatment.
- [ ] Pin `CommanderConnectionBlock` to its light theme.
- [ ] Build installer, run TypeScript and formatting checks, inspect diff, and verify dark-preference handling from generated CSS.
