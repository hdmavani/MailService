# kotlinx.serialization keeps what it needs through its own consumer rules.
# Models are only (de)serialized through their generated serializers.
-keepattributes *Annotation*, InnerClasses
