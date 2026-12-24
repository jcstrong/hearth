package skills

import _ "embed"

// HearthSkillMD is the canonical Hearth Agent Skill embedded from skills/hearth/SKILL.md.
//
//go:embed hearth/SKILL.md
var HearthSkillMD string

// HearthSkillMDEn is the English Hearth Agent Skill embedded from skills/hearth/SKILL.en.md.
//
//go:embed hearth/SKILL.en.md
var HearthSkillMDEn string
