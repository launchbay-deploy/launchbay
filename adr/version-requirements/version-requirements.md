# Version-requirements

Versinos already support arbitrary metadata. We will add support for _requiring_ certain metadata to exist on a version.

Lets implement the following:
- on the application level, implement a new "version_requirements" field. This will be a jsonb type that we will store various requirements on.
- The initial schema for this will look like this:
```json
{
  "version_type": {
    "type": "semver", //if set to semver, each new version must be a valid semver
    "prefix": "v"  //if set, each new version must start with this prefix
  },
  "version_metadata_requirements": [
    {
      "key": "version",  // the key of the metadata
      "type": "string",  // the type of the metadata. We will expand this later, to things like "git-commit" and other non-native types
      "optional": false  //if true, the metadata field can be missing. However if it exists, it must be of the specified type
    }
  ]
}
```

both "version_type" and "version_metadata_requirements" are optional. If they are not set, there won't be any constraints on the versions created

the "version_type.type" field currently only supports "semver". We will add support for other types later.
the "version_type.prefix" field is optional. If it is set, the versions must start with this prefix.

in "version_metadata_requirements", the "key" field is the key of the metadata field and is required. 
The "type" field is the type of the metadata field. It is optional and defaults to "string"
The "optional" field is a boolean that indicates whether the metadata field is optional or not. If it is not set, it defaults to false.


# Implementation details
- Although these fiels are stored in jsonb, we must have proper structs for them and parsers that can parse from json into a strongly typed struct and back
- we must be able to supply openapi schemas for these fields, similar to what we do for the step type library