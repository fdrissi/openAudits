import type { SaveStorage, StorageProvider } from './api/types';

// The rules of one storage. internal/validation/storage.go holds the same ones, and the cases in testdata keep
// the two equal.
const endpointShape = /^(https?):\/\/([a-z0-9](?:[a-z0-9.-]*[a-z0-9])?|\[[0-9a-f:.]+\])(?::([0-9]{1,5}))?$/;
const loopback = /^(?:localhost|127(?:\.[0-9]{1,3}){3}|\[::1\])$/;
const regionShape = /^[A-Za-z0-9-]{1,50}$/;
const bucketShape = /^[A-Za-z0-9][A-Za-z0-9._-]{1,61}[A-Za-z0-9]$/;
const folderShape = /^[A-Za-z0-9._-]+(?:\/[A-Za-z0-9._-]+)*$/;
const outside = /(?:^|\/)\.\.?(?:\/|$)/;
const keyIdShape = /^[!-~]{1,200}$/;
const secretShape = /^[!-~]{1,500}$/;

const trim = (text: string) => text.replace(/^[ \t\r\n]+|[ \t\r\n]+$/g, '');

// Takes away what comes along when a value is copied from a page.
export function cleanStorage(typed: SaveStorage): SaveStorage {
  const endpoint = trim(typed.endpoint).toLowerCase().replace(/\/+$/, '');
  return {
    ...typed,
    name: trim(typed.name),
    endpoint: endpoint && !endpoint.includes('://') ? `https://${endpoint}` : endpoint,
    region: trim(typed.region),
    bucket: trim(typed.bucket),
    folder: typed.folder.replace(/^[ \t\r\n/]+|[ \t\r\n/]+$/g, ''),
    keyId: trim(typed.keyId),
    secret: trim(typed.secret),
  };
}

export type StorageProblems = Partial<Record<keyof SaveStorage, string>>;

// What is wrong with a clean storage, by field. secretSaved is whether an empty secret can mean the one that is
// saved.
export function storageProblems(storage: SaveStorage, secretSaved: boolean): StorageProblems {
  const { provider, name, endpoint, region, bucket, folder, pathStyle, keyId, secret } = storage;
  const problems: StorageProblems = {};
  if (!presets.some((preset) => preset.provider === provider)) problems.provider = 'Choose the provider.';
  if ([...name].length > 100) problems.name = 'Use 100 characters or fewer.';
  const where = endpointProblem(endpoint, bucket);
  if (where) problems.endpoint = where;
  if (!region) problems.region = 'Type the region.';
  else if (!regionShape.test(region)) problems.region = 'Type the region as the provider writes it, like eu-central-1.';
  if (!bucket) problems.bucket = 'Type the name of the bucket.';
  else if (!bucketShape.test(bucket)) problems.bucket = 'Type the name of the bucket as the provider shows it.';
  else if (bucket.includes('.') && !pathStyle && endpoint.startsWith('https:')) problems.bucket = 'Turn on path style for a bucket with a dot in its name.';
  if (folder && (folder.length > 200 || !folderShape.test(folder) || outside.test(folder))) {
    problems.folder = 'Use letters, digits, dots, hyphens and underscores, with / between folders.';
  }
  if (!keyId) problems.keyId = 'Type the key ID.';
  else if (!keyIdShape.test(keyId)) problems.keyId = 'Type the key ID as the provider shows it, without spaces.';
  if (!secret) {
    if (!secretSaved) problems.secret = 'Type the secret key.';
  } else if (!secretShape.test(secret)) problems.secret = 'Type the secret key as the provider shows it, without spaces.';
  return problems;
}

function endpointProblem(address: string, bucket: string): string {
  if (!address) return 'Type the endpoint.';
  const parts = endpointShape.exec(address);
  const port = Number(parts?.[3] ?? 443);
  if (!parts || port < 1 || port > 65535) return 'Type only the address, like https://s3.example.com.';
  const host = parts[2]!;
  if (parts[1] === 'http' && !loopback.test(host)) return 'Use https. Without encryption only a storage on this computer can be used.';
  return bucket && host.startsWith(`${bucket.toLowerCase()}.`) ? 'Leave the bucket name out of the endpoint.' : '';
}

export type Preset = {
  provider: Exclude<StorageProvider, 'local'>;
  name: string;
  // {region} is what the person types as the region. Empty means that the provider has no pattern.
  endpoint: string;
  // How an endpoint looks, for one that cannot be made from the region.
  example: string;
  // An example of a region, or the one that is right for everyone when the endpoint has no pattern.
  region: string;
  pathStyle: boolean;
  // Where to find the values at this provider.
  where: string;
  // What a person should know about the bucket for as long as it is used.
  mind?: string;
};

// Checked against the documentation of each provider on 29 December 2026:
// Amazon S3      https://docs.aws.amazon.com/general/latest/gr/s3.html
//                https://docs.aws.amazon.com/AmazonS3/latest/userguide/VirtualHosting.html
// Backblaze B2   https://www.backblaze.com/docs/cloud-storage-call-the-s3-compatible-api
//                https://www.backblaze.com/docs/cloud-storage-s3-compatible-app-keys
//                https://www.backblaze.com/docs/cloud-storage-file-versions
// Cloudflare R2  https://developers.cloudflare.com/r2/api/s3/api/
//                https://developers.cloudflare.com/r2/api/tokens/
// Wasabi         https://docs.wasabi.com/docs/what-are-the-service-urls-for-wasabi-s-different-storage-regions
//                https://docs.wasabi.com/apidocs/rest-api-introduction
// DigitalOcean   https://docs.digitalocean.com/products/spaces/reference/aws-sdks/
//                (its example for Go signs for us-east-1, and has the datacenter only in the endpoint)
// MinIO          https://docs.min.io/aistor/reference/aistor-server/settings/core/
//                https://docs.min.io/aistor/reference/aistor-server/settings/site/
//                (path style is there. Port 9000 and us-east-1 are only where to start from.)
export const presets: Preset[] = [
  {
    provider: 'amazon', name: 'Amazon S3', endpoint: 'https://s3.{region}.amazonaws.com', example: 'https://s3.eu-central-1.amazonaws.com',
    region: 'eu-central-1', pathStyle: false,
    where: 'The region is the one you chose for the bucket. Keys are under your account name, Security credentials, Access keys. The secret is shown only once.',
  },
  {
    provider: 'backblaze', name: 'Backblaze B2', endpoint: 'https://s3.{region}.backblazeb2.com', example: 'https://s3.us-east-005.backblazeb2.com',
    region: 'us-east-005', pathStyle: false,
    where: 'The region is the part of the endpoint after s3, such as us-east-005. Make an app key: the app key ID is the key ID, and the app key is the secret. The master app key does not work.',
    mind: 'Backblaze keeps earlier versions of files. A photo that you remove here can stay in the bucket until a lifecycle rule deletes it.',
  },
  {
    provider: 'cloudflare', name: 'Cloudflare R2', endpoint: '', example: 'https://<account ID>.r2.cloudflarestorage.com',
    region: 'auto', pathStyle: false,
    where: 'On the R2 page, under Account Details, choose Manage next to API Tokens and make a token with Object Read & Write. The secret is shown only once. The region is auto. For a bucket with the EU as its jurisdiction the endpoint is https://<account ID>.eu.r2.cloudflarestorage.com.',
  },
  {
    provider: 'wasabi', name: 'Wasabi', endpoint: 'https://s3.{region}.wasabisys.com', example: 'https://s3.eu-central-1.wasabisys.com',
    region: 'eu-central-1', pathStyle: true,
    where: 'The region is the one you chose for the bucket. Keys are under Access Keys.',
  },
  {
    provider: 'digitalocean', name: 'DigitalOcean Spaces', endpoint: '', example: 'https://fra1.digitaloceanspaces.com',
    region: 'us-east-1', pathStyle: false,
    where: 'The endpoint starts with the datacenter of the Space, such as fra1. Leave the region at us-east-1. Keys are on the Access Keys tab of Spaces Object Storage. The secret is shown only once.',
  },
  {
    provider: 'minio', name: 'MinIO', endpoint: '', example: 'http://127.0.0.1:9000',
    region: 'us-east-1', pathStyle: true,
    where: 'The endpoint is the address of your own server, often with port 9000. Make an access key there. Start with us-east-1 as the region, and change it when your server has another.',
  },
  {
    provider: 'other', name: 'Other', endpoint: '', example: 'https://s3.example.com',
    region: '', pathStyle: false,
    where: 'Any storage that speaks the S3 API. The endpoint, the region and the keys are in its documentation and its console.',
  },
];

export function providerName(provider: StorageProvider): string {
  return presets.find((preset) => preset.provider === provider)?.name ?? 'This computer';
}

// The endpoint of a provider for a region, or nothing when only the person can know it.
export function endpointFor({ endpoint }: Preset, region: string): string {
  return region ? endpoint.replace('{region}', region.trim().toLowerCase()) : '';
}

// What the box under the form says when the server refuses: not again what already stands at a field that is marked.
export function refusalNote(message: string, problems: Partial<Record<string, string>>, shown: readonly string[]): string {
  const marked = Object.entries(problems).filter(([field]) => shown.includes(field));
  if (marked.length === 0) return message;
  const rest = marked.reduce((text, [, problem]) => text.replace(problem!, ''), message).trim();
  return `${rest} Look at the marked ${marked.length === 1 ? 'field' : 'fields'}.`.trim();
}
