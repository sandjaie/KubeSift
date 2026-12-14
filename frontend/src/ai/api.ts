/*
Purpose: Expose generated AI operations.
Used by: Workspace settings and cluster navigation.
Responsibilities: Keep renderer calls behind a mockable boundary.
Important: Never persist or log arguments.
*/
export { AIService as api } from "../../bindings/internal/desktop";
