import type { VisibilityRule } from '../utils/visibility'
import type { AutoGenerateIDConfig } from '@shared/utils/randomId'

/**
 * Node type definitions for Ekken workflow system.
 * These types define the contract between frontend and backend for node metadata and configuration.
 */

/**
 * Supported field types for node configuration
 */
// Catalog plugins can register field types beyond the built-in validators.
export type NodeFieldType = 'string' | 'number' | 'boolean' | 'json' | 'array' | (string & {})

export interface JsonObject {
  [key: string]: JsonValue
}

export interface JsonArray extends Array<JsonValue> {}

export type JsonValue = string | number | boolean | null | JsonArray | JsonObject
export type ActionFieldValue = JsonValue | undefined

/**
 * Visual tone for node output handles
 */
export type NodeOutputTone = 'success' | 'error' | 'warning' | 'info' | 'neutral'

/**
 * Configuration field definition for a node.
 * Defines the schema for a single configuration parameter.
 */
export interface NodeField {
  /** Unique identifier for this field */
  key: string

  /** Data type of this field */
  type: NodeFieldType

  /** Current value of this field (for node instances) */
  value?: ActionFieldValue

  /** Whether this field is required */
  required?: boolean

  /** Human-readable label for this field */
  label: string

  /** Valid options for this field (for dropdown/select inputs) */
  options?: JsonValue

  /** Default value for this field */
  default?: ActionFieldValue

  /** Legacy field keys automatically migrated to this field */
  aliases?: string[]
}

/**
 * Layout item for dynamic form rendering.
 */
export interface AutoLayout {
  /** Reference to field key or unique UI element key */
  key: string

  /** Flex span for grid layout (1-24) */
  flex: number

  /** UI component to use for rendering */
  component?: string

  /** Specific options for the UI component (e.g. placeholder, helper, visible_if) */
  options?: {
    [key: string]: unknown
    visible_if?: VisibilityRule
    auto_generate_id?: boolean | AutoGenerateIDConfig
  }
}

export interface NodeResponseType {
  mime?: string
  charset?: string
  encoding?: string
}

/**
 * Action variant with its own set of fields.
 * Used for nodes that have different configuration schemas based on the action.
 */
export interface NodeAction {
  type: string
  response_var?: string
  fields: Array<Pick<NodeField, 'key'> & Partial<NodeField>>
}

export interface NodeActionDefinition extends NodeAction {
  /** Unique action type (e.g., "login", "send") */
  type: string

  /** Variable name to save this action's output to */
  response_var?: string

  /** Human-readable label for this action */
  label: string

  /** Description of what this action does */
  description: string

  /** Configuration fields specific to this action */
  fields: NodeField[]

  /** Layout definition for dynamic form rendering */
  auto_layout?: AutoLayout[][]

  /** Whether this action produces a response that can be used in the workflow */
  has_response: boolean

  /** Optional visibility condition controlling when response fields are shown */
  response_visible_if?: VisibilityRule

  /** Response type details from backend spec */
  response_type?: NodeResponseType
}

/**
 * Output handle definition for a node.
 * Defines a connection point that can be used to route workflow execution.
 */
export interface HandleEdge {
  /** Unique identifier for this output handle */
  key: string

  /** Human-readable label for this output */
  label: string

  /** Visual style/tone for this output */
  tone: NodeOutputTone
}

/**
 * Complete node definition from the catalog.
 * This is the metadata that describes a node type and how to configure it.
 */
/**
 * Common metadata shared between node specifications and node instances.
 */
export interface NodeMetadata {
  /** Unique type identifier for this node */
  type: string

  /** Specification version for this node */
  version?: string

  /** Supported platforms using Go runtime.GOOS values. Empty means all platforms. */
  platforms?: string[]

  /** Version currently installed in the local node catalog. UI-only. */
  installedVersion?: string

  /** True when saved node data version differs from installed catalog version. UI-only. */
  needsReview?: boolean

  /** Categorization tags for organizing nodes in the UI */
  tags?: string[]

  /** Human-readable label for this node */
  label: string

  /** Detailed description of what this node does */
  description?: string

  /** Icon URL or identifier for visual representation */
  icon?: string
}

/**
 * Complete node definition from the catalog.
 * This is the metadata that describes a node type and how to configure it.
 */
export interface NodeDefinition extends NodeMetadata {
  /** Detailed description of what this node does */
  description: string


  /** Per-action field groups */
  actions: NodeActionDefinition[]

  /** Shared fields across all actions */
  global_fields?: NodeField[]

  /** Default action when using Actions pattern */
  default_action?: string

  /** Output handles from backend spec */
  output_handles: string[]

  /** Hide the target/input handle for start-only nodes */
  hide_input_handles?: boolean
}

/**
 * Runtime node instance in a workflow
 */
export interface WorkflowNode extends NodeMetadata {
  /** Unique instance ID */
  id: string

  /** Active action with its fields and values */
  action?: NodeAction

  /** Source type of the node (catalog or mynodes) */
  sourceType?: 'catalog' | 'mynodes'

  /** Custom name (if this is a mynode) */
  name?: string

  /** Output handles available for this node instance. UI-derived from catalog. */
  output_handles?: string[]

  /** Hide the target/input handle. UI-derived from catalog. */
  hide_input_handles?: boolean

  /** Position in the visual editor */
  position?: { x: number; y: number }

}



export interface FlowNodeData {
  id: string
  nodeType: string
  label: string
  version: string
  installedVersion?: string
  needsReview: boolean
  platforms: string[]
  description: string
  tags: string[]
  icon: string
  action?: NodeAction
  output_handles: string[]
  hide_input_handles: boolean
  action_has_response: boolean
  name?: string
  sourceType?: WorkflowNode['sourceType']
}

/** Props passed to built-in and plugin node forms. */
export interface NodeFormProps {
  node: { id: string; type?: string; data: FlowNodeData }
}

/**
 * Interface that node form components MUST implement.
 * Components must expose a getData() method that returns the current config.
 */
export interface NodeFormComponent {
  /** Props received by the component */
  $props: NodeFormProps

  /**
   * Returns the current configuration state.
   * This method MUST be exposed via expose() in the component setup.
   * The returned object should match the schema defined in the node's fields.
   *
   * @returns Configuration object with values for each field
   */
  getData(): NodeAction | null
}
