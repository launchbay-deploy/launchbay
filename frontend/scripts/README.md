# Build Scripts

## fix-generated-code.cjs

**Note: This script is currently NOT in use.** The issue it was designed to fix has been resolved by using `modelPropertyNaming=snake_case` in the OpenAPI generator configuration.

### Background

This script was created to fix duplicate field names in API payloads caused by the OpenAPI generator's use of spread operators when converting between snake_case (API) and camelCase (TypeScript).

### Solution Implemented

Instead of post-processing, we now use `modelPropertyNaming=snake_case` in the generator configuration (see `package.json`). This ensures:
- TypeScript properties use snake_case (matching the API spec)
- No property name conversion occurs
- Spread operators are harmless since property names match
- No duplicate fields in payloads

### If You Need to Switch Back to camelCase

If you prefer camelCase properties in TypeScript, you would need to:
1. Change `modelPropertyNaming=snake_case` to `modelPropertyNaming=camelCase` in `package.json`
2. Add `&& node scripts/fix-generated-code.cjs` to the end of the `generate-client` script
3. Update all code that accesses API model properties to use camelCase

Example differences:
```typescript
// With snake_case (current):
dimensionRule.rule_type
validation.matched_combination

// With camelCase (would require post-processing):
dimensionRule.ruleType
validation.matchedCombination
```

### The Script (for reference)

The script remains available for future use if needed. It:
1. Scans all TypeScript files in `src/generated/src/models/`
2. Finds functions named `FromJSONTyped` and `ToJSONTyped`
3. Removes spread operators that appear before explicit field mappings
4. Reports which files were modified

Usage:
```bash
node scripts/fix-generated-code.cjs
```
